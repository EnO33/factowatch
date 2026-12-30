// Package demo stands in for Docker with fake factories, one in each state.
package demo

import (
	"context"
	"fmt"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/parser"
)

// line is one log message, written age before the logs are read.
type line struct {
	age     time.Duration
	message string
}

// fake is a container and its log. Its name says what it is there to show.
type fake struct {
	name  string
	state string // of the container
	lines []line
}

var fakes = []fake{
	{"demo-working", "running", []line{
		{12 * time.Minute, "→ developer: implement the next roadmap item"}}},
	{"demo-checking", "running", []line{
		{3 * time.Minute, "gates on PR #12 (1a2b3c4)"}}},
	{"demo-idle", "running", []line{
		{20 * time.Minute, "✓ PR #11 merged"},
		{8 * time.Minute, "nothing to do"}}},
	{"demo-waiting", "running", []line{
		{95 * time.Minute, "the factory is waiting for the board: PR #7 needs a decision"}}},
	{"demo-paused", "running", []line{
		{30 * time.Minute, "factory:halt issue open: paused"}}},
	{"demo-failed", "running", []line{
		{5 * time.Minute, "✗ reviewer failed (exit status 1). Pausing 900s. See the log."}}},
	{"demo-stuck", "running", []line{
		{52 * time.Minute, "→ developer: fix PR #9"}}},
	{"demo-down", "exited", nil},
	{"demo-unknown", "running", nil},
}

// Source is a factory.Source that needs no Docker. The age of each line is
// counted from Now, so the states stay the same however long the demo runs.
type Source struct {
	Now func() time.Time
}

// Containers returns the fake containers, all marked as factories.
func (Source) Containers(context.Context) ([]docker.Container, error) {
	containers := make([]docker.Container, len(fakes))
	for i, f := range fakes {
		containers[i] = docker.Container{ID: f.name, Name: f.name, State: f.state, Labels: map[string]string{
			"factowatch.enable": "true",
			// Fixed, so that --stuck-after does not change what the demo shows.
			"factowatch.stuck-after": "45m",
		}}
	}
	return containers, nil
}

// Logs returns the orchestrator log of the container named by id.
func (s Source) Logs(_ context.Context, id string) ([]parser.Line, error) {
	now := s.Now().UTC()
	for _, f := range fakes {
		if f.name != id {
			continue
		}
		lines := make([]parser.Line, len(f.lines))
		for i, l := range f.lines {
			at := now.Add(-l.age)
			lines[i] = parser.Line{At: at, Text: fmt.Sprintf("%s [orchestrator] %s", at.Format(time.RFC3339), l.message)}
		}
		return lines, nil
	}
	return nil, fmt.Errorf("demo: no container %q", id)
}
