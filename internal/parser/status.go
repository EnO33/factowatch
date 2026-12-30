// Package parser reads what a factory is doing from its log lines. It does no I/O.
package parser

import (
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
	// Since is when the factory entered the current state or step.
	Since     time.Time `json:"since,omitzero"`
	RetryAt   time.Time `json:"retryAt,omitzero"`    // zero unless the factory announced a retry
	LastError string    `json:"lastError,omitempty"` // latest failure or warning, kept after the factory moves on
}

// Line is one log line and the time Docker received it, zero when unknown.
type Line struct {
	At   time.Time
	Text string
}

// Parse folds log lines, oldest first, into the status of the factory. The two
// protocols may be mixed. The state is Unknown when no line is recognised.
func Parse(lines []Line) Status {
	status := Status{State: Unknown}
	for _, line := range lines {
		text := strings.TrimSuffix(line.Text, "\r")
		next, ok := generic(text, line.At)
		if !ok {
			next, ok = orchestrator(text, status.State)
		}
		if ok {
			status = enter(status, next)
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
		next.LastError = prev.LastError
	}
	return next
}

// encodes reports whether t can be written as JSON. Not every time can: parsing
// accepts a zone offset of 24 hours, and adding a pause can pass the year 9999.
func encodes(t time.Time) bool {
	_, err := t.MarshalJSON()
	return err == nil
}
