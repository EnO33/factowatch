package parser

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Segment is a stretch of time a factory spent doing one thing.
type Segment struct {
	Kind   string    `json:"kind"`             // agent, gates, waiting, paused, failed or idle
	Label  string    `json:"label,omitempty"`  // the agent, or the cause of a pause
	Target string    `json:"target,omitempty"` // a pull request or the roadmap
	Start  time.Time `json:"start"`
	// End is zero when the log does not say when the segment ended: it is the last
	// one, or the factory started again.
	End     time.Time `json:"end,omitzero"`
	Outcome string    `json:"outcome,omitempty"`
}

// Timeline is what a factory did, according to its log.
type Timeline struct {
	Segments       []Segment `json:"segments"` // oldest first
	WorkingSeconds int64     `json:"workingSeconds"`
	WaitingSeconds int64     `json:"waitingSeconds"` // for the human
	Merged         int       `json:"merged"`
	SentBack       int       `json:"sentBack"`
	// Running says whether the container runs: the log cannot.
	Running bool `json:"running"`
}

// Segments cuts the log, oldest first, into what the factory did. A segment
// starts at the line that says so: what began before the first line read is left
// out. The last segment counts in the totals until now, unless now is zero, and
// one cut short by a restart not at all.
func Segments(lines []Line, now time.Time) Timeline {
	timeline := Timeline{Segments: []Segment{}}
	var status Status
	var step, current string // the step and target of the work
	for _, line := range lines {
		next, ok := read(line, status.State, step)
		if !ok {
			continue
		}
		target := next.target
		if next.State == Working || next.State == Checking {
			// A line that names no target is about the one of the work.
			target = cmp.Or(target, current)
			current, step = target, cmp.Or(next.Step, step)
		}
		status = enter(status, next.Status)
		if next.merged {
			timeline.Merged++
		}
		if next.sentBack {
			timeline.SentBack++
		}
		timeline.add(segment(status, target, next.Since), next)
	}
	for i, s := range timeline.Segments {
		end := s.End
		if end.IsZero() && i == len(timeline.Segments)-1 {
			end = now
		}
		if end.IsZero() {
			continue
		}
		// In seconds: no pair of times read from a log overflows them.
		seconds := max(0, end.Unix()-s.Start.Unix())
		switch s.Kind {
		case "agent", "gates":
			timeline.WorkingSeconds += seconds
		case "waiting":
			timeline.WaitingSeconds += seconds
		}
	}
	return timeline
}

// segment is the one a line opens at a time, leaving a factory in this status.
func segment(status Status, target string, at time.Time) Segment {
	s := Segment{Kind: string(status.State), Start: at}
	// The target of a generic step may be its name: the label already says it.
	if target != roadmap {
		target = pullRequest.FindString(target)
	}
	switch status.State {
	case Working:
		s.Kind, s.Label, s.Target = "agent", status.Step, target
	case Checking:
		s.Kind, s.Target = "gates", target
	case Waiting:
		s.Target = target
	case Paused, Failed:
		s.Label = status.Step
	}
	return s
}

// add ends the last segment and starts s, unless the line only says more about
// the last one.
func (t *Timeline) add(s Segment, said event) {
	// A warning may come once the run of the agent is over.
	if said.noEffect {
		for i, earlier := range slices.Backward(t.Segments) {
			if earlier.Kind == "agent" {
				if earlier.Label == said.stage {
					t.Segments[i].Outcome = "no effect"
				}
				break
			}
		}
	}
	if n := len(t.Segments); n > 0 {
		last := &t.Segments[n-1]
		if last.Kind == s.Kind && last.Label == s.Label && (s.Target == "" || s.Target == last.Target) {
			return
		}
		// Nothing says when a factory that starts again had stopped.
		if !said.starts {
			last.End = s.Start
		}
		if last.Outcome == "" {
			last.Outcome = outcome(*last, said)
		}
	}
	t.Segments = append(t.Segments, s)
}

// outcome is how a run of an agent or of the gates ended, "" when the line that
// follows it does not say.
func outcome(run Segment, said event) string {
	kind := run.Kind
	// What a line says of another pull request is not how these gates ended.
	other := pullRequest.FindString(said.target)
	switch {
	case kind != "agent" && kind != "gates", kind == "gates" && other != "" && other != run.Target:
		return ""
	case said.merged && kind == "gates":
		return "merged"
	case said.sentBack:
		return "sent back"
	case said.State == Failed:
		return "failed"
	case said.State == Waiting:
		return "blocked"
	case said.progress:
		return "done"
	}
	return ""
}

// read reads one line with the parser that knows it, given the state before it
// and the step of the last work.
func read(line Line, prev State, step string) (event, bool) {
	text := strings.TrimSuffix(line.Text, "\r")
	if said, ok := generic(text, line.At, prev, step); ok {
		return said, true
	}
	return orchestrator(text, prev)
}
