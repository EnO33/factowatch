package parser

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The cases of "Pipeline" in docs/SPEC.md. shown is the steps of the pipeline,
// stage the highlighted one.
func TestPipeline(t *testing.T) {
	const (
		developer = "→ developer: Mission: implement the next roadmap item."
		reviewer  = "→ reviewer: Mission: review PR #7."
		security  = "→ security: Mission: review PR #7."
		auditor   = "→ security-auditor: Mission: audit PR #7."
		gates     = "gates on PR #7 (603c91a)"
		merged    = "✓ PR #7 merged"
		all       = "developer reviewer security gates merge"
	)
	longest := strings.Repeat("a", 32)
	// As many unknown agents as a pipeline holds.
	const crowded = "a1 a2 a3 a4 a5 a6 a7 a8"
	crowd := func() (lines []string) {
		for _, name := range strings.Fields(crowded) {
			lines = append(lines, "→ "+name+": x")
		}
		return lines
	}
	full := []string{developer, reviewer, security, gates, merged}
	after := func(line string) []string { return append(slices.Clone(full), line) }
	tests := []struct {
		name         string
		lines        []string
		shown, stage string
	}{
		{"nothing logged", nil, "", ""},
		{"developer", []string{developer}, "developer", "developer"},
		{"reviewer", []string{developer, reviewer}, "developer reviewer", "reviewer"},
		{"security", []string{security}, "security", "security"},
		{"gates", []string{gates}, "gates", "gates"},
		{"merge", full, all, "merge"},
		{"with the auditor", []string{developer, reviewer, auditor}, "developer reviewer security-auditor", "security-auditor"},
		{"with the auditor, to the merge", []string{developer, reviewer, auditor, gates, merged}, "developer reviewer security-auditor gates merge", "merge"},
		{"without the auditor", []string{developer, reviewer, gates}, "developer reviewer gates", "gates"},
		{"a finished audit", []string{"✓ security-auditor (log: x)"}, "security-auditor", "security-auditor"},
		{"a failed audit", []string{"✗ security-auditor failed (x). Pausing 60s."}, "security-auditor", "security-auditor"},
		{"an audit without effect", []string{"⚠ security-auditor had no effect on PR #7: x"}, "security-auditor", "security-auditor"},
		{"generic auditor", []string{`{"state":"working","step":"security-auditor"}`}, "security-auditor", "security-auditor"},
		{"the order is the pipeline's, not the log's", []string{merged, gates, developer}, "developer gates merge", "developer"},
		{"a finished agent", []string{"✓ reviewer (log: x)"}, "reviewer", "reviewer"},
		{"a failed agent", []string{"✗ security failed (x). Pausing 60s."}, "security", "security"},
		{"an agent without effect", []string{"⚠ developer had no effect on PR #7: x"}, "developer", "developer"},
		{"a refused merge", []string{"✗ merge of PR #7 refused by GitHub"}, "merge", "merge"},
		{"an unknown agent comes first", after("→ architect: x"), "architect " + all, "architect"},
		{"unknown agents in order of appearance", []string{developer, "→ planner: x", "→ architect: x", "→ planner: x"}, "planner architect developer", "planner"},
		{"a finished unknown agent", []string{"✓ architect (log: x)"}, "architect", "architect"},
		{"a failed unknown agent", []string{"✗ architect failed (x). Pausing 60s."}, "architect", "architect"},
		{"an unknown agent without effect", []string{"⚠ architect had no effect on PR #7: x"}, "architect", "architect"},
		{"markup is not a name", after("→ <img src=x onerror=alert(1)>: x"), all, ""},
		{"a name with a space is not one", after("⚠ the architect had no effect on PR #7: x"), all, "merge"},
		{"an upper case name is not one", after("→ Architect: x"), all, ""},
		{"the longest name", []string{"→ " + longest + ": x"}, longest, longest},
		{"a name too long", []string{"→ " + longest + "a: x"}, "", ""},
		{"a name starting with a digit is not one", after("→ 1architect: x"), all, ""},
		{"a name starting with a hyphen is not one", after("→ -architect: x"), all, ""},
		{"a name starting with an underscore is not one", after("→ _architect: x"), all, ""},
		{"too many agents", append(crowd(), "→ ninth: x", developer, "→ ninth: x"), crowded + " developer", ""},
		{"a known agent is not capped", append(crowd(), developer), crowded + " developer", "developer"},
		{"a capped crowd still moves", append(crowd(), "→ a1: x"), crowded, "a1"},
		{"blocked stays where it was", []string{reviewer, "✗ PR #7: blocked for the board"}, "reviewer", "reviewer"},
		{"sent back stays where it was", []string{reviewer, "✗ PR #7 sent back to changes-requested"}, "reviewer", "reviewer"},
		{"starting", after("starting (repo=o/r, wip=1)"), all, ""},
		{"nothing to do", after("nothing to do"), all, ""},
		{"idle summary", after("the factory is idle: x"), all, ""},
		{"waiting for the board", after("the factory is waiting for the board: x"), all, ""},
		{"halted", after("factory:halt issue open: paused"), all, ""},
		{"disk full", after("workspace disk above 9 GB: paused"), all, ""},
		{"unknown message", after("hello"), all, "merge"},

		{"generic step", []string{`{"state":"working","step":"reviewer"}`}, "reviewer", "reviewer"},
		{"generic checking is the gates", []string{`{"state":"checking","step":"lint"}`}, "gates", "gates"},
		{"generic step named while checking", []string{`{"state":"checking","step":"security"}`}, "security", "security"},
		{"generic line without a step", []string{`{"state":"working","step":"developer"}`, `{"state":"failed"}`}, "developer", "developer"},
		{"generic run ending", []string{`{"state":"working","step":"merge"}`, `{"state":"idle"}`}, "merge", "merge"},
		{"generic rest", []string{`{"state":"working","step":"merge"}`, `{"state":"idle"}`, `{"state":"idle"}`}, "merge", ""},
		{"generic pause", []string{`{"state":"working","step":"merge"}`, `{"state":"paused"}`}, "merge", ""},
		{"generic unknown step", []string{`{"state":"working","step":"developer"}`, `{"state":"working","step":"architect"}`}, "architect developer", "architect"},
		{"generic unknown step at rest", []string{`{"state":"idle","step":"architect"}`}, "architect", "architect"},
		{"generic unknown step waiting", []string{`{"state":"waiting","step":"architect"}`}, "architect", "architect"},
		{"generic unknown step failing", []string{`{"state":"failed","step":"architect"}`}, "architect", "architect"},
		{"generic known step of a pause", []string{`{"state":"paused","step":"developer"}`}, "developer", "developer"},
		{"generic hostile step", []string{`{"state":"working","step":"developer"}`, `{"state":"working","step":"<b>x</b>"}`}, "developer", ""},
		{"generic cause of a pause is not an agent", []string{`{"state":"working","step":"developer"}`, `{"state":"paused","step":"quota"}`}, "developer", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := make([]Line, len(tt.lines))
			for i, text := range tt.lines {
				if strings.HasPrefix(text, "{") {
					lines[i] = stamped(i, "::factowatch:: "+text)
				} else {
					lines[i] = stamped(i, fmt.Sprintf("%s [orchestrator] %s", at(i).Format("2006-01-02T15:04:05Z"), text))
				}
			}
			got := Parse(lines)
			if shown := strings.Join(got.Pipeline, " "); shown != tt.shown || got.Stage != tt.stage {
				t.Errorf("got %q at %q, want %q at %q", shown, got.Stage, tt.shown, tt.stage)
			}
		})
	}
}
