package demo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

// The states must not depend on when the demo is looked at, nor on --stuck-after.
func TestEveryState(t *testing.T) {
	start := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	states := []parser.State{parser.Working, parser.Checking, parser.Idle, parser.Waiting,
		parser.Paused, parser.Failed, factory.Stuck, factory.Down, parser.Unknown}
	tests := []struct {
		name       string
		now        time.Time
		stuckAfter time.Duration
	}{
		{"at start", start, 45 * time.Minute},
		{"a day later", start.Add(24 * time.Hour), 45 * time.Minute},
		{"short delay", start, time.Second},
		{"long delay", start, 100 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := func() time.Time { return tt.now }
			watcher := factory.Watcher{Source: New(now), StuckAfter: tt.stuckAfter, Now: now}
			factories, err := watcher.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			got := map[parser.State]int{}
			stages := map[string]bool{}
			for _, f := range factories {
				got[f.State]++
				stages[f.Stage] = true
			}
			for _, stage := range []string{"developer", "reviewer", "security-auditor", "gates", "merge"} {
				if !stages[stage] {
					t.Errorf("no factory at %s", stage)
				}
			}
			for _, state := range states {
				if got[state] != 1 {
					t.Errorf("%d factories %s, want 1", got[state], state)
				}
			}
			if len(factories) != len(states) {
				t.Errorf("%d factories, want %d", len(factories), len(states))
			}
		})
	}
}

// A running factory is followed until the reader leaves; the log of a stopped
// one ends, as with Docker.
func TestFollow(t *testing.T) {
	source := New(time.Now)
	tests := []struct {
		id    string
		lines int
		want  error
	}{
		{"demo-working", 8, context.Canceled},
		{"demo-down", 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			got := 0
			err := source.Follow(ctx, tt.id, func(parser.Line) error {
				if got++; got == tt.lines {
					cancel()
				}
				return nil
			})
			if got != tt.lines || !errors.Is(err, tt.want) {
				t.Errorf("got %d lines and %v", got, err)
			}
		})
	}
	if err := source.Follow(context.Background(), "nope", nil); err == nil {
		t.Error("an unknown container is followed")
	}
}

// The demo has a timeline without Docker, from the time asked for.
func TestHistory(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC) }
	watcher := factory.Watcher{Source: New(now), Now: now}
	tests := []struct {
		since  time.Duration
		merged int
	}{
		{24 * time.Hour, 2},
		{time.Hour, 1},
	}
	for _, tt := range tests {
		got, err := watcher.Timeline(context.Background(), "demo-idle", now().Add(-tt.since))
		if err != nil || got.Merged != tt.merged {
			t.Errorf("since %v: got %+v, %v", tt.since, got, err)
		}
	}
}

// The actions of the demo change what the fake containers are, and only theirs.
func TestActions(t *testing.T) {
	watcher := factory.Watcher{Source: New(time.Now), StuckAfter: time.Hour, Now: time.Now}
	steps := []struct {
		action factory.Action
		state  parser.State
	}{
		{factory.Pause, parser.Paused},
		{factory.Unpause, parser.Working},
		{factory.Stop, factory.Down},
		{factory.Start, parser.Working},
		{factory.Restart, parser.Working},
	}
	for _, step := range steps {
		if _, err := watcher.Act(context.Background(), "demo-working", step.action, factory.Confirmed{}); err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}
		list, err := watcher.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range list {
			if f.Container == "demo-working" && f.State != step.state {
				t.Errorf("after %s: %s, want %s", step.action, f.State, step.state)
			}
			if f.Container == "demo-idle" && f.State != parser.Idle {
				t.Errorf("%s changed another factory", step.action)
			}
		}
	}
}

// The demo pauses and resumes its fake repositories, without GitHub.
func TestHalt(t *testing.T) {
	ctx := context.Background()
	source := New(time.Now)
	watcher := factory.Watcher{Source: source, Forge: source, StuckAfter: time.Hour, Now: time.Now}
	steps := []struct {
		factory string
		action  factory.Action // none: only look
		halted  bool
	}{
		{"demo-working", "", false},
		{"demo-working", factory.Halt, true},
		{"demo-paused", "", true},
		{"demo-working", factory.Resume, false},
		{"demo-paused", "", true}, // another repository
		{"demo-paused", factory.Resume, false},
	}
	for i, step := range steps {
		if step.action != "" {
			if _, err := watcher.Act(ctx, step.factory, step.action, factory.Confirmed{Repo: repoOf(t, watcher, step.factory)}); err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
		}
		if halted, err := watcher.Halted(ctx, step.factory); err != nil || halted != step.halted {
			t.Fatalf("step %d: halted %v, %v", i, halted, err)
		}
	}
}

// repoOf is the repository the list gives for a factory, as the page reads it.
func repoOf(t *testing.T, w factory.Watcher, id string) string {
	t.Helper()
	list, err := w.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		if f.Container == id {
			return f.Repo
		}
	}
	t.Fatalf("no factory %q", id)
	return ""
}

// The demo shows a blocked pull request and retries it, without GitHub.
func TestRetry(t *testing.T) {
	ctx := context.Background()
	source := New(time.Now)
	watcher := factory.Watcher{Source: source, Forge: source, StuckAfter: time.Hour, Now: time.Now}
	before, err := watcher.Review(ctx, "demo-waiting")
	if err != nil || !before.Blocked || before.Title == "" || len(before.Comments) == 0 {
		t.Fatalf("before: %+v, %v", before, err)
	}
	asked := factory.Confirmed{Repo: before.Repo, PR: before.PR, Text: "go on"}
	if _, err := watcher.Act(ctx, "demo-waiting", factory.Retry, asked); err != nil {
		t.Fatal(err)
	}
	after, err := watcher.Review(ctx, "demo-waiting")
	if err != nil || after.Blocked || len(after.Comments) != len(before.Comments)+1 ||
		after.Comments[len(after.Comments)-1].Body != "go on" {
		t.Errorf("after: %+v, %v", after, err)
	}
}
