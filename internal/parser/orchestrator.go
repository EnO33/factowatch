package parser

import (
	"regexp"
	"strings"
	"time"
)

var orchestratorLine = regexp.MustCompile(`^(\S+) \[orchestrator\] (.*)$`)

// rule is one row of the orchestrator table in docs/SPEC.md. read receives the
// submatches, the first being the whole message, and the time of the line.
type rule struct {
	message *regexp.Regexp
	read    func(m []string, at time.Time) Status
}

// idleSummary matches the messages that only say there is nothing left to pick up:
// they do not answer a factory that is waiting for the board.
var idleSummary = regexp.MustCompile(`^(?:the factory is idle: (.*)|nothing to do)$`)

var rules = []rule{
	on(`^starting \(repo=([^,]*), wip=\d+\)$`, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Detail: m[1]}
	}),
	on(`^→ ([^:]+): (.*)$`, func(m []string, _ time.Time) Status {
		return Status{State: Working, Step: m[1], Detail: m[2]}
	}),
	on(`^✓ (PR #\d+) merged$`, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Step: m[1]}
	}),
	on(`^✓ (\S+) \(log: .*\)$`, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Step: m[1]}
	}),
	on(`^✗ (\S+) failed \(.*\)\. Pausing (\d+)s\..*$`, func(m []string, at time.Time) Status {
		s := Status{State: Failed, Step: m[1], Detail: m[0], LastError: m[0]}
		if pause, err := time.ParseDuration(m[2] + "s"); err == nil {
			if retry := at.Add(pause); encodes(retry) {
				s.RetryAt = retry
			}
		}
		return s
	}),
	on(`^(?:⚠ .+ had no effect on .+: .*|✗ PR #\d+ sent back to changes-requested)$`, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Detail: m[0], LastError: m[0]}
	}),
	on(`^✗ (?:(PR #\d+): .*blocked for the board|merge of (PR #\d+) refused.*)$`, func(m []string, _ time.Time) Status {
		return Status{State: Waiting, Step: m[1] + m[2], Detail: m[0], LastError: m[0]}
	}),
	on(`^gates on (PR #\d+) \(.*\)$`, func(m []string, _ time.Time) Status {
		return Status{State: Checking, Step: m[1]}
	}),
	on(`^the factory is waiting for the board: (.*)$`, func(m []string, _ time.Time) Status {
		return Status{State: Waiting, Detail: m[1]}
	}),
	{idleSummary, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Detail: m[1]}
	}},
	on(`^factory:halt (?:issue open: paused|state unreadable: (.*))$`, func(m []string, _ time.Time) Status {
		return Status{State: Paused, Step: "halt", Detail: m[1]}
	}),
	on(`^workspace disk above \d+ GB: paused$`, func([]string, time.Time) Status {
		return Status{State: Paused, Step: "disk"}
	}),
}

func on(pattern string, read func([]string, time.Time) Status) rule {
	return rule{regexp.MustCompile(pattern), read}
}

// Orchestrator folds log lines, oldest first, into the status of the factory.
// The state is Unknown when no line is recognised.
func Orchestrator(lines []string) Status {
	status := Status{State: Unknown}
	for _, line := range lines {
		status = apply(status, strings.TrimSuffix(line, "\r"))
	}
	return status
}

// encodes reports whether t can be written as JSON. Not every time can: parsing
// accepts a zone offset of 24 hours, and adding a pause can pass the year 9999.
func encodes(t time.Time) bool {
	_, err := t.MarshalJSON()
	return err == nil
}

// apply returns the status after one line. Unrecognised lines change nothing.
func apply(prev Status, line string) Status {
	parts := orchestratorLine.FindStringSubmatch(line)
	if parts == nil {
		return prev
	}
	at, err := time.Parse(time.RFC3339, parts[1])
	if err != nil || !encodes(at) || (prev.State == Waiting && idleSummary.MatchString(parts[2])) {
		return prev
	}
	for _, r := range rules {
		m := r.message.FindStringSubmatch(parts[2])
		if m == nil {
			continue
		}
		next := r.read(m, at)
		next.Since = at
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
	return prev
}
