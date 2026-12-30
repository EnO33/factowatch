package parser

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// generic reads a line of the protocol any factory can print (docs/SPEC.md). at
// is the time Docker gives the line: without it nothing can be dated. prev is
// the state before the line, step the one of the work the factory was last on.
func generic(line string, at time.Time, prev State, step string) (event, bool) {
	payload, found := strings.CutPrefix(line, "::factowatch:: ")
	if !found || at.IsZero() || !encodes(at) {
		return event{}, false
	}
	var said struct {
		State        State
		Step, Detail string
	}
	if json.Unmarshal([]byte(payload), &said) != nil {
		return event{}, false
	}
	switch said.State {
	case Working, Checking, Idle, Waiting, Paused, Failed:
	default:
		return event{}, false
	}
	status := Status{State: said.State, Step: said.Step, Detail: said.Detail, Since: at}
	if said.State == Failed {
		status.LastError = said.Detail
	}
	// The protocol has no word for success: a run that ends without failing is one.
	ends := said.State == Idle && (prev == Working || prev == Checking)
	// The end of a run is about the target of that run, whatever it says: no target here.
	var target string
	if !ends {
		target = pullRequest.FindString(said.Step + " " + said.Detail)
		// Repeating the step of the work is still being about its target.
		if target == "" && said.Step != step {
			target = said.Step
		}
	}
	// A step of the pipeline is named by step, or is the gates when checking.
	// Without a step the factory stays where it was, unless it rests or pauses.
	// The step of a pause is its cause, not an agent.
	var stage string
	switch {
	case slices.Contains(pipeline, said.Step):
		stage = said.Step
	case said.State == Checking:
		stage = "gates"
	case said.State != Paused:
		stage = agentName.FindString(said.Step)
	}
	return event{
		stage:    stage,
		leaves:   said.Step != "" || said.State == Paused || said.State == Idle && !ends,
		Status:   status,
		target:   target,
		progress: said.State == Checking || ends,
	}, true
}
