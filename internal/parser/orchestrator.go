package parser

import (
	"cmp"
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

// stageMessage matches the messages that may name a step of the pipeline: the
// one non empty group is the step, still to be validated as an agentName.
var stageMessage = regexp.MustCompile(`^(?:✓ PR #\d+ (merge)d$|✗ (merge) of |(gates) on |→ ([^:]+): |✓ (\S+) \(log: |✗ (\S+) failed \(|⚠ (.+?) had no effect on )`)

// repository matches the owner/name form of a GitHub repository. A name made of
// dots only would change the path of a link.
var repository = regexp.MustCompile(`^[A-Za-z0-9_-]+/\.*[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// Repository returns name if it has that form, else nothing.
func Repository(name string) string {
	return repository.FindString(name)
}

var rules = []rule{
	on(`^starting \(repo=([^,]*), wip=\d+\)$`, func(m []string, _ time.Time) Status {
		return Status{State: Idle, Detail: m[1], Repo: Repository(m[1])}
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

// orchestrator reads one line of the orchestrator log, given the state before
// it. It reports false for a line that changes nothing.
func orchestrator(line string, prev State) (event, bool) {
	parts := orchestratorLine.FindStringSubmatch(line)
	if parts == nil {
		return event{}, false
	}
	at, err := time.Parse(time.RFC3339, parts[1])
	if err != nil || !encodes(at) || (prev == Waiting && idleSummary.MatchString(parts[2])) {
		return event{}, false
	}
	for _, r := range rules {
		if m := r.message.FindStringSubmatch(parts[2]); m != nil {
			next := r.read(m, at)
			next.Since = at
			said := event{
				Status:   next,
				target:   pullRequest.FindString(m[0]),
				progress: next.State == Checking || strings.HasPrefix(m[0], "✓ "),
				merged:   strings.HasPrefix(m[0], "✓ PR #"),
				starts:   strings.HasPrefix(m[0], "starting "),
				sentBack: strings.HasPrefix(m[0], "✗ PR #") && strings.HasSuffix(m[0], " sent back to changes-requested"),
				noEffect: strings.HasPrefix(m[0], "⚠ "),
			}
			if s := stageMessage.FindStringSubmatch(m[0]); s != nil {
				said.stage = agentName.FindString(strings.Join(s[1:], ""))
			}
			// A pause, a rest that names nothing and reports nothing wrong, or a
			// mission for an agent whose name is not a step.
			said.leaves = next.State == Paused || next.State == Working || next.Step == "" && next.LastError == ""
			if next.State == Working {
				said.target = cmp.Or(said.target, roadmap)
			}
			return said, true
		}
	}
	return event{}, false
}
