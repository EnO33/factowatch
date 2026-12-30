// Package parser reads what a factory is doing from its log lines. It does no I/O.
package parser

import "time"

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
	State  State
	Step   string // agent, pull request or cause of a pause
	Detail string
	// Since is when the factory entered the current state or step.
	Since     time.Time
	RetryAt   time.Time // zero unless the factory announced a retry
	LastError string    // latest failure or warning, kept after the factory moves on
}
