package factory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
)

// forge is a GitHub that holds the open halt issues of one ready repository.
type forge struct {
	Forge // nil: no pull request is read on this one
	open  []int
	next  int
	err   error
}

func (*forge) Ready(repo string) bool { return repo == "owner/name" }
func (f *forge) HaltIssues(context.Context, string) ([]int, error) {
	return slices.Clone(f.open), f.err
}
func (f *forge) OpenHalt(context.Context, string) error {
	f.next++
	f.open = append(f.open, f.next)
	return f.err
}
func (f *forge) CloseIssue(_ context.Context, _ string, number int) error {
	f.open = slices.DeleteFunc(f.open, func(n int) bool { return n == number })
	return f.err
}

func labelled(repo string, f Forge) Watcher {
	return Watcher{Forge: f, Now: time.Now, Source: fake{containers: []docker.Container{{
		ID: "a", Name: "alpha", State: "running",
		Labels: map[string]string{"factowatch.enable": "true", "factowatch.repo": repo},
	}}}}
}

func TestPauseThenResume(t *testing.T) {
	ctx := context.Background()
	issues := &forge{}
	w := labelled("owner/name", issues)
	step := func(action Action, open int) {
		t.Helper()
		if _, err := w.Act(ctx, "alpha", action, Confirmed{Repo: "owner/name"}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		halted, err := w.Halted(ctx, "alpha")
		if err != nil || halted != (open > 0) || len(issues.open) != open {
			t.Fatalf("after %s: halted %v, issues %v, %v", action, halted, issues.open, err)
		}
	}
	step(Halt, 1)
	step(Halt, 1) // already paused: no second issue
	issues.open = append(issues.open, 40)
	step(Resume, 0)
	step(Resume, 0)
}

func TestHaltNeedsARepository(t *testing.T) {
	tests := []struct {
		name, repo string
		forge      Forge
		want       bool
	}{
		{"ready", "owner/name", &forge{}, true},
		{"not listed", "owner/other", &forge{}, false},
		{"no actions", "owner/name", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := labelled(tt.repo, tt.forge)
			list, err := w.List(context.Background())
			if err != nil || len(list) != 1 || list[0].Halt != tt.want {
				t.Fatalf("listed %+v, %v", list, err)
			}
			if tt.want {
				return
			}
			_, halted := w.Halted(context.Background(), "alpha")
			_, acted := w.Act(context.Background(), "alpha", Halt, Confirmed{Repo: tt.repo})
			if !errors.Is(halted, ErrNoForge) || !errors.Is(acted, ErrNoForge) {
				t.Errorf("errors %v and %v, want %v", halted, acted, ErrNoForge)
			}
		})
	}
}

func TestForgeFailures(t *testing.T) {
	broken := errors.New("dial failed")
	for _, action := range []Action{Halt, Resume} {
		w := labelled("owner/name", &forge{open: []int{1}, err: broken})
		_, err := w.Act(context.Background(), "alpha", action, Confirmed{Repo: "owner/name"})
		if !errors.Is(err, ErrForge) || !errors.Is(err, broken) || !strings.Contains(err.Error(), "owner/name") {
			t.Errorf("%s: error %v", action, err)
		}
	}
	w := labelled("owner/name", &forge{})
	if _, err := w.Halted(context.Background(), "nope"); !errors.Is(err, ErrUnknown) {
		t.Errorf("unknown factory: %v", err)
	}
}

// The log may name another repository by the time the owner confirms.
func TestHaltOnlyTheConfirmedRepository(t *testing.T) {
	for _, action := range []Action{Halt, Resume} {
		for _, confirmed := range []string{"owner/other", ""} {
			issues := &forge{open: []int{7}}
			if action == Halt {
				issues.open = nil
			}
			before := len(issues.open)
			_, err := labelled("owner/name", issues).Act(context.Background(), "alpha", action, Confirmed{Repo: confirmed})
			if !errors.Is(err, ErrMoved) || len(issues.open) != before {
				t.Errorf("%s confirmed for %q: %v, issues %v", action, confirmed, err, issues.open)
			}
		}
	}
}
