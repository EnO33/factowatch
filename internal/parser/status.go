// Package parser reads what a factory is doing from its log lines. It does no I/O.
package parser

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// State is what a factory is doing.
type State string

// The states a log can express. The others are derived from the container and the clock.
const (
	Unknown  State = "unknown"
	Working  State = "working"
	Checking State = "checking"
	Idle     State = "idle"
	Waiting  State = "waiting"
	Paused   State = "paused"
	Failed   State = "failed"
)

// Status is the situation of a factory according to its log.
type Status struct {
	State  State  `json:"state"`
	Step   string `json:"step,omitempty"` // agent, pull request or cause of a pause
	Detail string `json:"detail,omitempty"`
	// Repo is the GitHub repository, as owner/name, if the log has said it.
	Repo string `json:"repo,omitempty"`
	// Since is when the factory entered the current state or step.
	Since   time.Time `json:"since,omitzero"`
	RetryAt time.Time `json:"retryAt,omitzero"` // zero unless the factory announced a retry
	// LastError is the latest failure or warning, kept until its target progresses.
	LastError   string    `json:"lastError,omitempty"`
	LastErrorAt time.Time `json:"lastErrorAt,omitzero"`
	// Pipeline is the steps of the pipeline the log has named, in their order.
	Pipeline []string `json:"pipeline,omitempty"`
	Stage    string   `json:"stage,omitempty"` // the one the factory is at, if any
}

// Line is one log line and the time Docker received it, zero when unknown.
type Line struct {
	At   time.Time
	Text string
}

// pullRequest finds the target a line names.
var pullRequest = regexp.MustCompile(`PR #\d+`)

// pipeline is the known steps a change goes through, in their order. Any other
// agent comes before them.
var pipeline = []string{"developer", "reviewer", "security", "security-auditor", "gates", "merge"}

// agentName is what an agent may be called to be a step: a log is untrusted.
var agentName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// maxAgents is how many agents outside the known steps a pipeline holds.
const maxAgents = 8

// PullRequestNumber returns the number of the first pull request the texts name,
// taken in order, or 0.
func PullRequestNumber(texts ...string) int {
	for _, text := range texts {
		if name := pullRequest.FindString(text); name != "" {
			// A number too large to hold is none.
			if n, err := strconv.Atoi(strings.TrimPrefix(name, "PR #")); err == nil {
				return n
			}
		}
	}
	return 0
}

// roadmap is the target of a mission that names no pull request.
const roadmap = "roadmap"

// event is what one line says.
type event struct {
	Status
	target   string // empty for the one the factory is on
	progress bool   // the target moved forward
	merged   bool   // a pull request was merged, which also moves the roadmap forward
	stage    string // the step of the pipeline the line names, if it names one
	leaves   bool   // the factory is no longer at any step of the pipeline
	starts   bool   // the factory starts, saying which repository it works on
	sentBack bool   // a pull request was sent back to the developer
	noEffect bool   // the run of an agent changed nothing
}

// Parse folds log lines, oldest first, into the status of the factory. The two
// protocols may be mixed. The state is Unknown when no line is recognised.
func Parse(lines []Line) Status {
	status := Status{State: Unknown}
	// The targets of the work and of the last error. Only the end of a log is read,
	// so the mission may be missing: the work is then about the roadmap.
	current, failing := roadmap, ""
	var step string // the step of the work
	var stage, repo string
	var agents []string        // those outside the known steps, in order of appearance
	named := map[string]bool{} // the known steps the log has named
	for _, line := range lines {
		next, ok := read(line, status.State, step)
		if !ok {
			continue
		}
		target := cmp.Or(next.target, current)
		if next.State == Working || next.State == Checking {
			current, step = target, cmp.Or(next.Step, step)
		}
		if next.progress && target == failing || next.merged && failing == roadmap {
			status.LastError, status.LastErrorAt = "", time.Time{}
		}
		if next.LastError != "" {
			failing, next.LastErrorAt = target, next.Since
		}
		switch {
		case next.stage == "":
			if next.leaves {
				stage = ""
			}
		case slices.Contains(pipeline, next.stage):
			stage, named[next.stage] = next.stage, true
		case slices.Contains(agents, next.stage):
			stage = next.stage
		case len(agents) < maxAgents:
			stage, agents = next.stage, append(agents, next.stage)
		default: // one agent too many: the factory is at no step shown
			stage = ""
		}
		if next.starts {
			repo = next.Repo
		}
		status = enter(status, next.Status)
	}
	status.Stage, status.Repo, status.Pipeline = stage, repo, agents
	for _, s := range pipeline {
		if named[s] {
			status.Pipeline = append(status.Pipeline, s)
		}
	}
	return status
}

// enter returns the status that follows prev once a line has said next.
func enter(prev, next Status) Status {
	if next.State == prev.State && (next.Step == "" || next.Step == prev.Step) {
		next.Since = prev.Since
		if next.Step == "" {
			next.Step = prev.Step
		}
	}
	if next.LastError == "" {
		next.LastError, next.LastErrorAt = prev.LastError, prev.LastErrorAt
	}
	return next
}

// encodes reports whether t can be written as JSON. Not every time can: parsing
// accepts a zone offset of 24 hours, and adding a pause can pass the year 9999.
func encodes(t time.Time) bool {
	_, err := t.MarshalJSON()
	return err == nil
}
