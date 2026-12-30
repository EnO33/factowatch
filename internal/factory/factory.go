// Package factory finds the factories among the containers and says what each is doing.
package factory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/parser"
)

// The states that come from the container and the clock rather than from the log.
const (
	Stuck parser.State = "stuck"
	Down  parser.State = "down"
)

// Source is what a Watcher reads. *docker.Client implements it.
type Source interface {
	Containers(ctx context.Context) ([]docker.Container, error)
	Logs(ctx context.Context, id string) ([]parser.Line, error)
	Follow(ctx context.Context, id string, emit func(parser.Line) error) error
	History(ctx context.Context, id string, since time.Time) ([]parser.Line, error)
	Pause(ctx context.Context, id string) error
	Unpause(ctx context.Context, id string) error
	Restart(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
	Start(ctx context.Context, id string) error
}

// Forge is where the halt issues and pull requests of repositories are. *github.Client implements it.
type Forge interface {
	Ready(repo string) bool
	HaltIssues(ctx context.Context, repo string) ([]int, error)
	OpenHalt(ctx context.Context, repo string) error
	CloseIssue(ctx context.Context, repo string, number int) error
	PullRequest(ctx context.Context, repo string, number int) (PullRequest, error)
	Comments(ctx context.Context, repo string, number, total int) ([]Comment, error)
	Comment(ctx context.Context, repo string, number int, text string) error
	AddLabel(ctx context.Context, repo string, number int, label string) error
	RemoveLabel(ctx context.Context, repo string, number int, label string) error
}

// Tail gives emit the log of one factory, then each new line, until the log
// ends, ctx is over or emit fails.
type Tail func(ctx context.Context, emit func(parser.Line) error) error

// ErrUnknown says that no factory has the name asked for.
var ErrUnknown = errors.New("no such factory")

// ErrState says that an action does not apply to the container as it is.
var ErrState = errors.New("the container is not in a state for this action")

// ErrNoForge says that the repository of a factory cannot be acted on.
var ErrNoForge = errors.New("no GitHub actions for this factory")

// ErrMoved says that a factory no longer names the repository or the pull
// request its owner confirmed an action for.
var ErrMoved = errors.New("the repository or pull request of this factory is not the one confirmed")

// ErrForge marks a failure that comes from the forge rather than from Docker.
var ErrForge = errors.New("GitHub request failed")

// Action is one of the things that can be done to a factory.
type Action string

// The actions on the container, named after those of Docker, then those on the
// factory itself, through its repository.
const (
	Pause   Action = "pause"
	Unpause Action = "unpause"
	Restart Action = "restart"
	Stop    Action = "stop"
	Start   Action = "start"
	Halt    Action = "halt"
	Resume  Action = "resume"
	Retry   Action = "retry"
)

// Confirmed is what the owner confirmed with an action that writes to GitHub.
type Confirmed struct {
	Repo string
	PR   int    // of a retry
	Text string // of a retry: the decision to post
}

// applicable lists the actions of each state of a container.
var applicable = map[string][]Action{
	"running":    {Pause, Restart, Stop},
	"paused":     {Unpause},
	"restarting": {Stop},
	"exited":     {Start},
	"created":    {Start},
}

// Factory is one factory and its situation.
type Factory struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	parser.Status
	Actions []Action `json:"actions,omitempty"` // those its container allows now
	Halt    bool     `json:"halt,omitempty"`    // it can be halted and resumed
	Retry   int      `json:"retry,omitempty"`   // the pull request it waits on, to retry
}

// Watcher discovers factories.
type Watcher struct {
	Source     Source
	Watch      []string // names of containers that are factories whatever they log
	StuckAfter time.Duration
	Forge      Forge // nil: no factory is halted or resumed
	Now        func() time.Time
}

// attention ranks the states shown first. The others share the rank zero.
var attention = map[parser.State]int{Stuck: 3, parser.Failed: 2, parser.Waiting: 1}

// List returns the factories: stuck, failed and waiting first, then by name, so
// that a card only moves when its factory starts or stops needing attention.
func (w Watcher) List(ctx context.Context) ([]Factory, error) {
	containers, err := w.Source.Containers(ctx)
	if err != nil {
		return nil, err
	}
	factories := []Factory{} // encodes as [] rather than null
	for _, c := range containers {
		if f, ok := w.inspect(ctx, c); ok {
			factories = append(factories, f)
		}
	}
	// Once the context is over every log fails: the list would be silently short.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	slices.SortFunc(factories, func(a, b Factory) int {
		return cmp.Or(
			cmp.Compare(attention[b.State], attention[a.State]),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Container, b.Container))
	})
	return factories, nil
}

// Tail returns the log of the factory whose container is name. No other
// container can be followed.
func (w Watcher) Tail(ctx context.Context, name string) (Tail, error) {
	c, _, err := w.find(ctx, name)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, emit func(parser.Line) error) error {
		return w.Source.Follow(ctx, c.ID, emit)
	}, nil
}

// Timeline returns what the factory whose container is name did since a time.
func (w Watcher) Timeline(ctx context.Context, name string, since time.Time) (parser.Timeline, error) {
	c, _, err := w.find(ctx, name)
	if err != nil {
		return parser.Timeline{}, err
	}
	lines, err := w.Source.History(ctx, c.ID, since)
	if err != nil {
		return parser.Timeline{}, err
	}
	// The log does not tell when a container stopped: nothing counts until now.
	var now time.Time
	running := c.State == "running"
	if running {
		now = w.Now()
	}
	timeline := parser.Segments(lines, now)
	timeline.Running = running
	return timeline, nil
}

// Act does action to the factory whose container is name, and to no other. It
// returns the display name of the factory, when there is one. A halt, a resume or
// a retry only writes to what the owner confirmed: a log may name another
// repository or pull request at any time.
func (w Watcher) Act(ctx context.Context, name string, action Action, asked Confirmed) (string, error) {
	c, found, err := w.find(ctx, name)
	if err != nil {
		return "", err
	}
	// These are about the repository: the state of the container does not matter.
	switch action {
	case Halt, Resume:
		return found.Name, w.halt(ctx, found, action, asked.Repo)
	case Retry:
		return found.Name, w.retry(ctx, found, asked)
	}
	if !slices.Contains(applicable[c.State], action) {
		return found.Name, ErrState
	}
	do := map[Action]func(context.Context, string) error{
		Pause:   w.Source.Pause,
		Unpause: w.Source.Unpause,
		Restart: w.Source.Restart,
		Stop:    w.Source.Stop,
		Start:   w.Source.Start,
	}[action]
	return found.Name, do(ctx, c.ID)
}

// Halted says whether the repository of the factory named name has an open halt
// issue.
func (w Watcher) Halted(ctx context.Context, name string) (bool, error) {
	_, found, err := w.find(ctx, name)
	if err != nil {
		return false, err
	}
	if !found.Halt {
		return false, ErrNoForge
	}
	open, err := w.Forge.HaltIssues(ctx, found.Repo)
	if err != nil {
		return false, fmt.Errorf("%w: %w", ErrForge, err)
	}
	return len(open) > 0, nil
}

// halt opens a halt issue unless one is open, or closes every open one.
func (w Watcher) halt(ctx context.Context, f Factory, action Action, confirmed string) error {
	if !f.Halt {
		return ErrNoForge
	}
	if confirmed != f.Repo {
		return ErrMoved
	}
	open, err := w.Forge.HaltIssues(ctx, f.Repo)
	switch {
	case err != nil:
	case action == Halt && len(open) == 0:
		err = w.Forge.OpenHalt(ctx, f.Repo)
	case action == Resume:
		for _, number := range open {
			if err = w.Forge.CloseIssue(ctx, f.Repo, number); err != nil {
				break
			}
		}
	}
	if err != nil {
		return fmt.Errorf("%w: %s %q: %w", ErrForge, action, f.Repo, err)
	}
	return nil
}

// find returns the factory named name and its container, or ErrUnknown.
func (w Watcher) find(ctx context.Context, name string) (docker.Container, Factory, error) {
	containers, err := w.Source.Containers(ctx)
	if err != nil {
		return docker.Container{}, Factory{}, err
	}
	for _, c := range containers {
		if c.Name != name {
			continue
		}
		found, ok := w.inspect(ctx, c)
		if !ok {
			break
		}
		return c, found, nil
	}
	return docker.Container{}, Factory{}, ErrUnknown
}

// inspect reads one container and reports whether it is a factory.
func (w Watcher) inspect(ctx context.Context, c docker.Container) (Factory, bool) {
	lines, err := w.Source.Logs(ctx, c.ID)
	status := parser.Parse(lines)
	marked := c.Labels["factowatch.enable"] == "true" || slices.Contains(w.Watch, c.Name)
	if !marked && status.State == parser.Unknown {
		// This also skips a container whose logs cannot be read, for instance
		// because of its log driver: nothing says it is a factory.
		return Factory{}, false
	}
	if err != nil {
		// The cause is only logged: it may say much about the host.
		log.Printf("factowatch: logs of %q: %q", c.Name, err)
		status.LastError, status.LastErrorAt = docker.Summary("cannot read the logs", err), time.Time{}
	}
	// The log does not tell when a container stopped or was paused: no step, no since.
	halted := parser.Status{State: Down, Repo: status.Repo, LastError: status.LastError, LastErrorAt: status.LastErrorAt}
	switch {
	case c.State == "paused":
		status, status.State, status.Detail = halted, parser.Paused, "container paused"
	case c.State != "running":
		status = halted
	case w.stuck(c, status):
		status.State = Stuck
	}
	// The label, when set, has the only word on the repository: a value that is not
	// one links nowhere, whatever the log says.
	if repo := c.Labels["factowatch.repo"]; repo != "" {
		status.Repo = parser.Repository(repo)
	}
	name := cmp.Or(c.Labels["factowatch.name"], c.Labels["com.docker.compose.project"], c.Name)
	halt := w.Forge != nil && w.Forge.Ready(status.Repo)
	f := Factory{Name: name, Container: c.Name, Status: status, Actions: applicable[c.State], Halt: halt}
	if halt {
		f.Retry = waitingOn(status)
	}
	return f, true
}

// stuck reports whether a factory has been busy for too long. The label of the
// container overrides the delay; a value that is not a positive duration is ignored.
func (w Watcher) stuck(c docker.Container, s parser.Status) bool {
	if s.State != parser.Working && s.State != parser.Checking {
		return false
	}
	after := w.StuckAfter
	if d, err := time.ParseDuration(c.Labels["factowatch.stuck-after"]); err == nil && d > 0 {
		after = d
	}
	return w.Now().Sub(s.Since) > after
}
