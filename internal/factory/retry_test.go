package factory

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/parser"
)

// pulls is a forge with one pull request, which records what is written to it.
type pulls struct {
	forge
	labels []string
	fail   string // the write that fails
	writes []string
}

func (p *pulls) PullRequest(context.Context, string, int) (PullRequest, error) {
	return PullRequest{Title: "T", Labels: p.labels, Comments: 1}, nil
}
func (p *pulls) Comments(context.Context, string, int, int) ([]Comment, error) {
	return []Comment{{Body: "why"}}, nil
}
func (p *pulls) write(what string) error {
	p.writes = append(p.writes, what)
	if p.fail != "" && what[:len(p.fail)] == p.fail {
		return errors.New("refused")
	}
	return nil
}
func (p *pulls) Comment(_ context.Context, repo string, n int, text string) error {
	return p.write("comment " + repo + "#" + strconv.Itoa(n) + " " + text)
}
func (p *pulls) AddLabel(_ context.Context, _ string, _ int, label string) error {
	return p.write("add " + label)
}
func (p *pulls) RemoveLabel(_ context.Context, _ string, _ int, label string) error {
	return p.write("remove " + label)
}

// logged is a factory of owner/name whose log ends with message.
func logged(f Forge, message string) Watcher {
	return Watcher{Forge: f, Now: time.Now, Source: fake{
		containers: []docker.Container{{ID: "a", Name: "alpha", State: "running",
			Labels: map[string]string{"factowatch.repo": "owner/name"}}},
		logs: []parser.Line{{Text: "2026-12-30T10:00:00Z [orchestrator] " + message}},
	}}
}

const boardWaits = "the factory is waiting for the board: PR #7 needs a decision"

func TestRetry(t *testing.T) {
	const text = "  Keep the API.\nGo on. "
	comment := "comment owner/name#7 " + text
	ok := Confirmed{Repo: "owner/name", PR: 7, Text: text}
	tests := []struct {
		name    string
		labels  []string
		message string
		asked   Confirmed
		fail    string
		writes  []string
		want    error
	}{
		{name: "status label", labels: []string{"size:s", "status:blocked"},
			writes: []string{comment, "add status:in-review", "remove status:blocked"}},
		{name: "plain label", labels: []string{"Blocked"}, writes: []string{comment, "remove Blocked"}},
		{name: "not blocked", labels: []string{"status:in-review"}, want: ErrNotBlocked},
		{name: "empty", asked: Confirmed{Repo: "owner/name", PR: 7}, want: ErrNoText},
		{name: "blank", asked: Confirmed{Repo: "owner/name", PR: 7, Text: " \n\t"}, want: ErrNoText},
		{name: "other repository", asked: Confirmed{Repo: "owner/other", PR: 7, Text: "x"}, want: ErrMoved},
		{name: "other pull request", asked: Confirmed{Repo: "owner/name", PR: 8, Text: "x"}, want: ErrMoved},
		{name: "not waiting", message: "gates on PR #7 (1a2b)", want: ErrMoved},
		{name: "comment refused", labels: []string{"blocked"}, fail: "comment", writes: []string{comment}, want: ErrForge},
		// Nothing is removed once the new label is refused: the PR keeps a state.
		{name: "label refused", labels: []string{"status:blocked"}, fail: "add",
			writes: []string{comment, "add status:in-review"}, want: ErrPosted},
		{name: "removal refused", labels: []string{"blocked"}, fail: "remove",
			writes: []string{comment, "remove blocked"}, want: ErrPosted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.asked == (Confirmed{}) {
				tt.asked = ok
			}
			if tt.message == "" {
				tt.message = boardWaits
			}
			p := &pulls{labels: tt.labels, fail: tt.fail}
			_, err := logged(p, tt.message).Act(context.Background(), "alpha", Retry, tt.asked)
			if !errors.Is(err, tt.want) || !slices.Equal(p.writes, tt.writes) {
				t.Errorf("wrote %q, error %v", p.writes, err)
			}
		})
	}
}

func TestReview(t *testing.T) {
	p := &pulls{labels: []string{"blocked"}}
	got, err := logged(p, boardWaits).Review(context.Background(), "alpha")
	if err != nil || got.Repo != "owner/name" || got.PR != 7 || got.Title != "T" || !got.Blocked ||
		len(got.Comments) != 1 || p.writes != nil {
		t.Errorf("got %+v, %v, wrote %q", got, err, p.writes)
	}
	if _, err := logged(p, "nothing to do").Review(context.Background(), "alpha"); !errors.Is(err, ErrNotBlocked) {
		t.Errorf("idle: %v", err)
	}
	if _, err := logged(nil, boardWaits).Review(context.Background(), "alpha"); !errors.Is(err, ErrNoForge) {
		t.Errorf("without a forge: %v", err)
	}
}

// Only a factory waiting on a pull request of a ready repository names one.
func TestRetryIsListed(t *testing.T) {
	tests := []struct {
		name, message string
		forge         Forge
		want          int
	}{
		{"board", boardWaits, &pulls{}, 7},
		{"blocked", "✗ PR #9: 3 rounds, blocked for the board", &pulls{}, 9},
		{"no pull request", "the factory is waiting for the board: a choice", &pulls{}, 0},
		{"working", "→ developer: PR #7", &pulls{}, 0},
		{"no actions", boardWaits, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list, err := logged(tt.forge, tt.message).List(context.Background())
			if err != nil || len(list) != 1 || list[0].Retry != tt.want {
				t.Fatalf("listed %+v, %v", list, err)
			}
		})
	}
}
