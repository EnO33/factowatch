package parser

import (
	"encoding/json"
	"strings"
	"time"
)

// generic reads a line of the protocol any factory can print (docs/SPEC.md). at
// is the time Docker gives the line: without it nothing can be dated.
func generic(line string, at time.Time) (Status, bool) {
	payload, found := strings.CutPrefix(line, "::factowatch:: ")
	if !found || at.IsZero() || !encodes(at) {
		return Status{}, false
	}
	var said struct {
		State        State
		Step, Detail string
	}
	if json.Unmarshal([]byte(payload), &said) != nil {
		return Status{}, false
	}
	switch said.State {
	case Working, Checking, Idle, Waiting, Paused, Failed:
	default:
		return Status{}, false
	}
	status := Status{State: said.State, Step: said.Step, Detail: said.Detail, Since: at}
	if said.State == Failed {
		status.LastError = said.Detail
	}
	return status, true
}
