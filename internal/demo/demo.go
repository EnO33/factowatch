// Package demo stands in for Docker with fake factories, one in each state.
package demo

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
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
	repo  string // of the label, when the log names none
}

// after returns the log of a factory that has been through the whole pipeline
// once, then wrote last.
func after(last ...line) []line {
	return append([]line{
		{6 * time.Hour, "starting (repo=EnO33/factowatch, wip=1)"},
		{5 * time.Hour, "→ developer: implement the next roadmap item"},
		{4 * time.Hour, "→ reviewer: review PR #6"},
		{3 * time.Hour, "→ security-auditor: audit PR #6"},
		{160 * time.Minute, "⚠ security-auditor had no effect on PR #6: no verdict posted"},
		{150 * time.Minute, "gates on PR #6 (0f9e8d7)"},
		{140 * time.Minute, "✓ PR #6 merged"},
	}, last...)
}

// pausedRepo is the repository of the factory that starts paused.
const pausedRepo = "EnO33/paused-demo"

var fakes = []fake{
	{"demo-working", "running", after(
		line{12 * time.Minute, "→ developer: implement the next roadmap item"}), ""},
	{"demo-checking", "running", after(
		line{3 * time.Minute, "gates on PR #12 (1a2b3c4)"}), ""},
	{"demo-idle", "running", after(
		line{8 * time.Minute, "✓ PR #11 merged"}), ""},
	{"demo-waiting", "running", after(
		line{95 * time.Minute, "the factory is waiting for the board: PR #7 needs a decision"}), ""},
	{"demo-paused", "running", []line{
		{30 * time.Minute, "factory:halt issue open: paused"}}, pausedRepo},
	{"demo-failed", "running", after(
		line{5 * time.Minute, "✗ reviewer failed (exit status 1). Pausing 900s. See the log."}), ""},
	// This one has no developer nor merge: a step never logged is not shown.
	{"demo-stuck", "running", []line{
		{3 * time.Hour, "→ architect: design the change"},
		{2 * time.Hour, "→ reviewer: review PR #9"},
		{52 * time.Minute, "→ security-auditor: audit PR #9"}}, ""},
	{"demo-down", "exited", nil, ""},
	{"demo-unknown", "running", nil, ""},
}

// Source is a factory.Source and a factory.Forge that needs no Docker nor GitHub.
// The age of each line is counted from Now, so the states stay the same however
// long the demo runs.
type Source struct {
	Now func() time.Time

	mu      sync.Mutex
	changed map[string]string // the state of the containers an action was run on
	halted  map[string]bool   // the repositories with an open halt issue
	labels  []string          // of the one blocked pull request
	said    []factory.Comment // on it, since the demo started
}

// New returns a demo with every container as it starts.
func New(now func() time.Time) *Source {
	return &Source{Now: now, changed: map[string]string{}, halted: map[string]bool{pausedRepo: true},
		labels: []string{"status:blocked"}}
}

func (s *Source) state(f fake) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cmp.Or(s.changed[f.name], f.state)
}

func (s *Source) set(id, state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed[id] = state
	return nil
}

// The actions only change the fake state: the logs stay as they are.

// Pause marks a fake container paused.
func (s *Source) Pause(_ context.Context, id string) error { return s.set(id, "paused") }

// Unpause marks a fake container running.
func (s *Source) Unpause(_ context.Context, id string) error { return s.set(id, "running") }

// Restart marks a fake container running.
func (s *Source) Restart(_ context.Context, id string) error { return s.set(id, "running") }

// Stop marks a fake container exited.
func (s *Source) Stop(_ context.Context, id string) error { return s.set(id, "exited") }

// Start marks a fake container running.
func (s *Source) Start(_ context.Context, id string) error { return s.set(id, "running") }

// Ready accepts every repository: none of the demo is real.
func (s *Source) Ready(repo string) bool { return repo != "" }

// HaltIssues returns one fake issue while a repository is halted.
func (s *Source) HaltIssues(_ context.Context, repo string) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.halted[repo] {
		return []int{1}, nil
	}
	return nil, nil
}

// OpenHalt marks a fake repository halted.
func (s *Source) OpenHalt(_ context.Context, repo string) error { return s.halt(repo, true) }

// CloseIssue marks a fake repository resumed.
func (s *Source) CloseIssue(_ context.Context, repo string, _ int) error { return s.halt(repo, false) }

func (s *Source) halt(repo string, halted bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.halted[repo] = halted
	return nil
}

// PullRequest returns the one fake pull request, whatever is asked for.
func (s *Source) PullRequest(ctx context.Context, repo string, number int) (factory.PullRequest, error) {
	comments, err := s.Comments(ctx, repo, number, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	return factory.PullRequest{Title: "feat: keep the old flag as an alias",
		Labels: slices.Clone(s.labels), Comments: len(comments)}, err
}

// Comments returns those of the fake pull request.
func (s *Source) Comments(context.Context, string, int, int) ([]factory.Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]factory.Comment{{Author: "reviewer", At: s.Now().Add(-100 * time.Minute),
		Body: "Third round: should the old flag stay as an alias? The board has to decide."}}, s.said...), nil
}

// Comment adds one to the fake pull request.
func (s *Source) Comment(_ context.Context, _ string, _ int, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.said = append(s.said, factory.Comment{Author: "you", At: s.Now(), Body: text})
	return nil
}

// AddLabel labels the fake pull request.
func (s *Source) AddLabel(_ context.Context, _ string, _ int, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.labels = append(s.labels, label)
	return nil
}

// RemoveLabel removes a label of the fake pull request.
func (s *Source) RemoveLabel(_ context.Context, _ string, _ int, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.labels = slices.DeleteFunc(s.labels, func(l string) bool { return l == label })
	return nil
}

// Containers returns the fake containers, all marked as factories.
func (s *Source) Containers(context.Context) ([]docker.Container, error) {
	containers := make([]docker.Container, len(fakes))
	for i, f := range fakes {
		labels := map[string]string{
			"factowatch.enable": "true",
			// Fixed, so that --stuck-after does not change what the demo shows.
			"factowatch.stuck-after": "45m",
			"factowatch.repo":        f.repo,
		}
		containers[i] = docker.Container{ID: f.name, Name: f.name, State: s.state(f), Labels: labels}
	}
	return containers, nil
}

// Follow gives the log of the container named by id. That of a running one then
// stays open, as with Docker, until ctx is over.
func (s *Source) Follow(ctx context.Context, id string, emit func(parser.Line) error) error {
	lines, err := s.Logs(ctx, id)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if err := emit(line); err != nil {
			return err
		}
	}
	for _, f := range fakes {
		if f.name == id && s.state(f) == "running" {
			<-ctx.Done()
			return ctx.Err()
		}
	}
	return nil
}

// History returns the lines of the log dated since a time.
func (s *Source) History(ctx context.Context, id string, since time.Time) ([]parser.Line, error) {
	lines, err := s.Logs(ctx, id)
	return slices.DeleteFunc(lines, func(l parser.Line) bool { return l.At.Before(since) }), err
}

// Logs returns the orchestrator log of the container named by id.
func (s *Source) Logs(_ context.Context, id string) ([]parser.Line, error) {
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
