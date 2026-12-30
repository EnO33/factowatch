package parser

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// FuzzParse gives the parser any log: whatever it says, what comes out can be
// sent to the page, and names only what a log may name.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"2026-12-30T10:00:00Z [orchestrator] starting (repo=EnO33/factowatch, wip=1)\n" +
			"2026-12-30T10:01:00Z [orchestrator] → developer: PR #3\n" +
			"2026-12-30T10:02:00Z [orchestrator] gates on PR #3 (abc)\n" +
			"2026-12-30T10:03:00Z [orchestrator] ✓ PR #3 merged",
		"2026-12-30T10:00:00Z [orchestrator] ✗ reviewer failed (x). Pausing 900s.",
		"9999-12-31T23:59:59Z [orchestrator] ✗ reviewer failed (x). Pausing 99999999999s.",
		"2026-12-30T10:00:00+24:00 [orchestrator] nothing to do\r",
		`::factowatch:: {"state":"working","step":"architect","detail":"PR #9"}`,
		`::factowatch:: {"state":"failed","step":"<b>","detail":"\u0000"}`,
		"→ a: \n→ b: \n→ c: \n→ d: \n→ e: \n→ f: \n→ g: \n→ h: \n→ i: ",
	} {
		f.Add(seed, int64(1798624800))
	}
	f.Fuzz(func(t *testing.T, log string, seconds int64) {
		var lines []Line
		for i, text := range strings.Split(log, "\n") {
			at := time.Unix(seconds, 0).Add(time.Duration(i) * time.Second).UTC()
			lines = append(lines, Line{At: at, Text: text})
			if level := Level(lines[i]); !slices.Contains([]string{"", "step", "warning", "error"}, level) {
				t.Errorf("level %q", level)
			}
		}
		status := Parse(lines)
		if !slices.Contains([]State{Unknown, Working, Checking, Idle, Waiting, Paused, Failed}, status.State) {
			t.Errorf("state %q", status.State)
		}
		if status.Repo != "" && Repository(status.Repo) != status.Repo {
			t.Errorf("repository %q", status.Repo)
		}
		if len(status.Pipeline) > maxAgents+len(pipeline) {
			t.Errorf("%d steps", len(status.Pipeline))
		}
		for _, step := range status.Pipeline {
			if !agentName.MatchString(step) {
				t.Errorf("step %q", step)
			}
		}
		if status.Stage != "" && !slices.Contains(status.Pipeline, status.Stage) {
			t.Errorf("stage %q outside of %q", status.Stage, status.Pipeline)
		}
		timeline := Segments(lines, time.Unix(1798624800, 0))
		if timeline.WorkingSeconds < 0 || timeline.WaitingSeconds < 0 {
			t.Errorf("negative totals: %+v", timeline)
		}
		for _, value := range []any{status, timeline} {
			if _, err := json.Marshal(value); err != nil {
				t.Error(err)
			}
		}
	})
}
