package parser

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestTimeline(t *testing.T) {
	start := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	at := func(minute int) time.Time { return start.Add(time.Duration(minute) * time.Minute) }
	said := func(minute int, message string) Line {
		return Line{At: at(minute), Text: fmt.Sprintf("%s [orchestrator] %s", at(minute).Format(time.RFC3339), message)}
	}
	generic := func(minute int, payload string) Line {
		return Line{At: at(minute), Text: "::factowatch:: " + payload}
	}
	// seg is a segment from a minute to another, -1 while it is not over.
	seg := func(kind, label, target string, from, to int, outcome string) Segment {
		s := Segment{Kind: kind, Label: label, Target: target, Start: at(from), Outcome: outcome}
		if to >= 0 {
			s.End = at(to)
		}
		return s
	}
	const now = 100
	tests := []struct {
		name  string
		lines []Line
		down  bool
		want  Timeline
	}{
		{"nothing", []Line{{Text: "hello"}}, false, Timeline{Segments: []Segment{}}},
		{"a change from mission to merge", []Line{
			said(0, "→ developer: implement PR #6"),
			said(10, "✓ developer (log: a.log)"),
			said(11, "gates on PR #6 (abc)"),
			said(15, "✓ PR #6 merged"),
		}, false, Timeline{WorkingSeconds: 14 * 60, Merged: 1, Segments: []Segment{
			seg("agent", "developer", "PR #6", 0, 10, "done"),
			seg("idle", "", "", 10, 11, ""),
			seg("gates", "", "PR #6", 11, 15, "merged"),
			seg("idle", "", "", 15, -1, ""),
		}}},
		// The mission and the gates began before the first line read.
		{"a log starting mid step", []Line{
			{At: at(0), Text: "compiling"},
			said(5, "✓ developer (log: a.log)"),
			said(8, "✓ PR #6 merged"),
		}, false, Timeline{Merged: 1, Segments: []Segment{seg("idle", "", "", 5, -1, "")}}},
		{"repeats do not split", []Line{
			said(0, "→ reviewer: review PR #6"),
			said(5, "→ reviewer: review PR #6"),
			said(10, "✗ PR #6: three rounds, blocked for the board"),
			said(20, "the factory is waiting for the board: PR #6"),
			said(30, "nothing to do"),
		}, false, Timeline{WorkingSeconds: 10 * 60, WaitingSeconds: 90 * 60, Segments: []Segment{
			seg("agent", "reviewer", "PR #6", 0, 10, "blocked"),
			seg("waiting", "", "PR #6", 10, -1, ""),
		}}},
		{"sent back, failed and paused", []Line{
			said(0, "gates on PR #6 (abc)"),
			said(2, "✗ PR #6 sent back to changes-requested"),
			said(3, "→ developer: fix PR #6"),
			said(5, "✗ developer failed (exit status 1). Pausing 900s. See the log."),
			said(20, "factory:halt issue open: paused"),
		}, false, Timeline{WorkingSeconds: 4 * 60, SentBack: 1, Segments: []Segment{
			seg("gates", "", "PR #6", 0, 2, "sent back"),
			seg("idle", "", "", 2, 3, ""),
			seg("agent", "developer", "PR #6", 3, 5, "failed"),
			seg("failed", "developer", "", 5, 20, ""),
			seg("paused", "halt", "", 20, -1, ""),
		}}},
		{"no effect, said after the end", []Line{
			said(0, "→ developer: go on"),
			said(4, "✓ developer (log: a.log)"),
			said(4, "⚠ developer had no effect on roadmap: no PR"),
		}, false, Timeline{WorkingSeconds: 4 * 60, Segments: []Segment{
			seg("agent", "developer", "roadmap", 0, 4, "no effect"),
			seg("idle", "", "", 4, -1, ""),
		}}},
		{"no effect, ending the mission", []Line{
			said(0, "→ developer: go on"),
			said(4, "⚠ developer had no effect on roadmap: no PR"),
		}, false, Timeline{WorkingSeconds: 4 * 60, Segments: []Segment{
			seg("agent", "developer", "roadmap", 0, 4, "no effect"),
			seg("idle", "", "", 4, -1, ""),
		}}},
		{"generic protocol", []Line{
			generic(0, `{"state":"working","step":"build","detail":"PR #2"}`),
			generic(3, `{"state":"working"}`),
			generic(5, `{"state":"checking"}`),
			generic(9, `{"state":"idle"}`),
		}, false, Timeline{WorkingSeconds: 9 * 60, Segments: []Segment{
			seg("agent", "build", "PR #2", 0, 5, "done"),
			seg("gates", "", "PR #2", 5, 9, "done"),
			seg("idle", "", "", 9, -1, ""),
		}}},
		{"a new target in the same step", []Line{
			generic(0, `{"state":"working","step":"build","detail":"PR #2"}`),
			generic(10, `{"state":"working","step":"build","detail":"PR #3"}`),
			generic(15, `{"state":"idle"}`),
		}, false, Timeline{WorkingSeconds: 15 * 60, Segments: []Segment{
			seg("agent", "build", "PR #2", 0, 10, ""),
			seg("agent", "build", "PR #3", 10, 15, "done"),
			seg("idle", "", "", 15, -1, ""),
		}}},
		{"a new mission for the same agent", []Line{
			said(0, "→ developer: implement PR #6"),
			said(10, "→ developer: implement PR #7"),
			said(15, "✓ developer (log: a.log)"),
		}, false, Timeline{WorkingSeconds: 15 * 60, Segments: []Segment{
			seg("agent", "developer", "PR #6", 0, 10, ""),
			seg("agent", "developer", "PR #7", 10, 15, "done"),
			seg("idle", "", "", 15, -1, ""),
		}}},
		{"a wait that names another pull request first", []Line{
			said(0, "✗ PR #6: three rounds, blocked for the board"),
			said(10, "the factory is waiting for the board: PR #5, PR #6"),
		}, false, Timeline{WaitingSeconds: 100 * 60, Segments: []Segment{
			seg("waiting", "", "PR #6", 0, 10, ""),
			seg("waiting", "", "PR #5", 10, -1, ""),
		}}},
		// Nothing says when the container stopped before it started again.
		{"a mission cut short by a restart", []Line{
			said(0, "→ developer: implement PR #6"),
			said(70, "starting (repo=a/b, wip=1)"),
			said(71, "→ developer: implement PR #6"),
		}, false, Timeline{WorkingSeconds: 29 * 60, Segments: []Segment{
			seg("agent", "developer", "PR #6", 0, -1, ""),
			seg("idle", "", "", 70, 71, ""),
			seg("agent", "developer", "PR #6", 71, -1, ""),
		}}},
		{"a wait cut short by a restart", []Line{
			said(0, "✗ PR #6: three rounds, blocked for the board"),
			said(70, "starting (repo=a/b, wip=1)"),
		}, false, Timeline{Segments: []Segment{
			seg("waiting", "", "PR #6", 0, -1, ""),
			seg("idle", "", "", 70, -1, ""),
		}}},
		{"gates on another pull request say nothing of the first", []Line{
			said(0, "gates on PR #6 (abc)"),
			said(5, "gates on PR #7 (def)"),
			said(9, "✓ PR #8 merged"),
		}, false, Timeline{WorkingSeconds: 9 * 60, Merged: 1, Segments: []Segment{
			seg("gates", "", "PR #6", 0, 5, ""),
			seg("gates", "", "PR #7", 5, 9, ""),
			seg("idle", "", "", 9, -1, ""),
		}}},
		{"a run going on counts until now", []Line{said(70, "→ developer: go on")}, false,
			Timeline{WorkingSeconds: 30 * 60, Segments: []Segment{seg("agent", "developer", "roadmap", 70, -1, "")}}},
		// Nothing says when a container that is not running stopped.
		{"a stopped container counts nothing more", []Line{said(70, "→ developer: go on")}, true,
			Timeline{Segments: []Segment{seg("agent", "developer", "roadmap", 70, -1, "")}}},
		{"times that go back count nothing", []Line{said(9, "→ developer: go"), said(2, "✓ developer (log: a)")}, false,
			Timeline{Segments: []Segment{seg("agent", "developer", "roadmap", 9, 2, "done"), seg("idle", "", "", 2, -1, "")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			until := at(now)
			if tt.down {
				until = time.Time{}
			}
			if got := Segments(tt.lines, until); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
