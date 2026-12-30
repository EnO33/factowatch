package parser

import (
	"fmt"
	"testing"
	"time"
)

// The cases of "Errors and warnings" in docs/SPEC.md. Line i of a case is
// written at minute i. kept is the minute of the error still shown, -1 for none.
func TestErrorsLastUntilTheirTargetProgresses(t *testing.T) {
	const (
		implement = "→ developer: Mission: implement the next roadmap item."
		fix       = "→ developer: Mission: fix PR #7."
		review    = "→ reviewer: Mission: review PR #7."
		other     = "→ developer: Mission: fix PR #8."
		done      = "✓ developer (log: x)"
		reviewed  = "✓ reviewer (log: x)"
		failed    = "✗ developer failed (x). Pausing 1800s."
		noEffect  = "⚠ agent had no effect on the roadmap: attempt 1 of 3"
		back      = "✗ PR #7 sent back to changes-requested"
		blocked   = "✗ PR #7: blocked for the board"
		refused   = "✗ merge of PR #7 refused by GitHub"
		gates     = "gates on PR #7 (603c91a)"
		merged    = "✓ PR #7 merged"
		merged8   = "✓ PR #8 merged"

		build    = `{"state":"working","step":"build"}`
		broken   = `{"state":"failed","step":"build","detail":"red"}`
		rest     = `{"state":"idle"}`
		check    = `{"state":"checking","step":"build"}`
		deploy   = `{"state":"working","step":"deploy"}`
		onPR     = `{"state":"working","step":"qa","detail":"PR #7"}`
		brokenPR = `{"state":"failed","detail":"red"}`
		otherPR  = `{"state":"checking","step":"qa","detail":"PR #8"}`
		qaRed    = `{"state":"failed","step":"qa","detail":"red"}`
		qaCheck  = `{"state":"checking","step":"qa","detail":"PR #7"}`
		qaOnPR8  = `{"state":"working","step":"qa","detail":"PR #8"}`
		qaRest   = `{"state":"idle","step":"qa"}`
	)
	tests := []struct {
		name  string
		lines []string
		kept  int
	}{
		{"nothing happened since", []string{back}, 0},
		{"a repeat is as recent as its last line", []string{back, back}, 1},
		{"a later error replaces it", []string{back, implement, failed}, 2},
		{"an agent starting is not progress", []string{back, fix}, 0},
		{"an agent succeeds on the pull request", []string{back, fix, done}, -1},
		{"another agent succeeds on it", []string{fix, failed, review, reviewed}, -1},
		{"an agent succeeds on another pull request", []string{back, other, done}, 0},
		{"an agent succeeds on the roadmap, not the pull request", []string{back, implement, done}, 0},
		{"gates start on the pull request", []string{back, gates}, -1},
		{"the pull request is merged", []string{blocked, merged}, -1},
		{"a refused merge succeeds later", []string{refused, merged}, -1},
		{"another pull request is merged", []string{back, merged8}, 0},
		{"a failure is answered by the same mission", []string{implement, failed, implement, done}, -1},
		{"a failure on the roadmap, then a fix elsewhere", []string{implement, failed, fix, done}, 1},
		{"a failure on the roadmap, then a merge", []string{implement, failed, merged8}, -1},
		{"a warning stays after its own run", []string{implement, done, noEffect}, 2},
		{"a warning is answered by the next run", []string{implement, done, noEffect, implement, done}, -1},
		{"a warning about a review belongs to the pull request", []string{review, reviewed, noEffect, other, done}, 2},
		{"a warning about a review ends with its merge", []string{review, reviewed, noEffect, merged}, -1},
		{"an idle summary is not progress", []string{implement, failed, "nothing to do"}, 1},
		{"a failure without its mission, then an agent on the roadmap", []string{failed, implement, done}, -1},
		{"a failure without its mission, then a merge", []string{failed, merged8}, -1},
		{"a failure without its mission, then an agent and a merge", []string{failed, implement, done, merged8}, -1},
		{"a warning without its mission, then an agent on the roadmap", []string{noEffect, implement, done}, -1},
		{"a warning without its mission, then a merge", []string{noEffect, merged8}, -1},

		{"generic: a run of the step succeeds", []string{broken, build, rest}, -1},
		{"generic: a run starting is not progress", []string{broken, build}, 0},
		{"generic: resting after a failure is not progress", []string{broken, rest}, 0},
		{"generic: checks start on the step", []string{broken, check}, -1},
		{"generic: another step succeeds", []string{broken, deploy, rest}, 0},
		{"generic: the pull request progresses", []string{onPR, brokenPR, onPR, rest}, -1},
		{"generic: another pull request progresses", []string{onPR, brokenPR, otherPR}, 1},
		{"generic: a failure repeating its step, then a run of the pull request", []string{onPR, qaRed, onPR, rest}, -1},
		{"generic: a failure repeating its step, then checks on the pull request", []string{onPR, qaRed, qaCheck}, -1},
		{"generic: a failure repeating its step, then another pull request", []string{onPR, qaRed, qaOnPR8, qaRest}, 1},
		{"generic: a failure naming another step is about that step", []string{onPR, broken, onPR, rest}, 1},
		{"generic: the run ends naming a pull request", []string{broken, build, `{"state":"idle","detail":"opened PR #12"}`}, -1},
		{"generic: the run ends naming another step", []string{broken, build, `{"state":"idle","step":"done"}`}, -1},
		{"generic: the run ends naming a failed pull request", []string{`{"state":"failed","step":"qa","detail":"PR #7 red"}`, build, `{"state":"idle","detail":"built, next is PR #7"}`}, 0},
		{"generic: a failure repeating the step of checks", []string{qaCheck, qaRed, qaCheck}, -1},
		{"generic: a step said at rest does not take the pull request", []string{onPR, `{"state":"idle","step":"build"}`, broken, check}, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := make([]Line, len(tt.lines))
			for i, text := range tt.lines {
				prefix := fmt.Sprintf("%s [orchestrator] ", at(i).Format(time.RFC3339))
				if text[0] == '{' {
					prefix = "::factowatch:: "
				}
				lines[i] = stamped(i, prefix+text)
			}
			got := Parse(lines)
			var want time.Time
			if tt.kept >= 0 {
				want = at(tt.kept)
			}
			if got.LastErrorAt != want || (got.LastError == "") != (tt.kept < 0) {
				t.Errorf("got %q at %v, want the error of minute %d", got.LastError, got.LastErrorAt, tt.kept)
			}
		})
	}
}
