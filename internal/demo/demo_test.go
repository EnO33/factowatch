package demo

import (
	"context"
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
			watcher := factory.Watcher{Source: Source{Now: now}, StuckAfter: tt.stuckAfter, Now: now}
			factories, err := watcher.List(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			got := map[parser.State]int{}
			for _, f := range factories {
				got[f.State]++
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
