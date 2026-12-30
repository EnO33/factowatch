package parser

import (
	"reflect"
	"testing"
	"time"
)

// at is the time of minute m in the hour the test lines are written in.
func at(m int) time.Time { return time.Date(2026, 12, 30, 10, m, 0, 0, time.UTC) }

// plain is a log without Docker timestamps, which orchestrator lines do not need.
func plain(texts ...string) []Line {
	lines := make([]Line, len(texts))
	for i, text := range texts {
		lines[i].Text = text
	}
	return lines
}

// One literal line for every row of the table in docs/SPEC.md.
func TestOrchestratorRows(t *testing.T) {
	const (
		failed  = "✗ developer failed (probable usage limit). Pausing 1800s. Log: /tmp/1-developer.json"
		noop    = "⚠ agent had no effect on the roadmap: attempt 1 of 3"
		back    = "✗ PR #7 sent back to changes-requested"
		blocked = "✗ PR #7: 4 review rounds without agreement, blocked for the board"
		refused = "✗ merge of PR #7 refused by GitHub"
	)
	tests := []struct {
		message string
		want    Status
	}{
		{"starting (repo=EnO33/factowatch, wip=1)", Status{State: Idle, Detail: "EnO33/factowatch", Repo: "EnO33/factowatch"}},
		{"→ developer: Mission: fix PR #7.", Status{State: Working, Step: "developer", Detail: "Mission: fix PR #7."}},
		{"✓ reviewer (log: /tmp/1-reviewer.json)", Status{State: Idle, Step: "reviewer"}},
		{failed, Status{State: Failed, Step: "developer", Detail: failed, LastError: failed, RetryAt: at(30)}},
		{noop, Status{State: Idle, Detail: noop, LastError: noop}},
		{"gates on PR #7 (603c91a)", Status{State: Checking, Step: "PR #7"}},
		{"✓ PR #7 merged", Status{State: Idle, Step: "PR #7"}},
		{back, Status{State: Idle, Detail: back, LastError: back}},
		{blocked, Status{State: Waiting, Step: "PR #7", Detail: blocked, LastError: blocked}},
		{refused, Status{State: Waiting, Step: "PR #7", Detail: refused, LastError: refused}},
		{"the factory is waiting for the board: #7, #9", Status{State: Waiting, Detail: "#7, #9"}},
		{"the factory is idle: roadmap complete", Status{State: Idle, Detail: "roadmap complete"}},
		{"nothing to do", Status{State: Idle}},
		{"factory:halt issue open: paused", Status{State: Paused, Step: "halt"}},
		{"factory:halt state unreadable: HTTP 502", Status{State: Paused, Step: "halt", Detail: "HTTP 502"}},
		{"workspace disk above 20 GB: paused", Status{State: Paused, Step: "disk"}},
	}
	for _, tt := range tests {
		t.Run(tt.message, func(t *testing.T) {
			tt.want.Since = at(0)
			if tt.want.LastError != "" {
				tt.want.LastErrorAt = at(0)
			}
			got := Parse(plain("2026-12-30T10:00:00Z [orchestrator] " + tt.message))
			if !sameStatus(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestOrchestratorFold(t *testing.T) {
	const (
		work   = "2026-12-30T10:00:00Z [orchestrator] → developer: build"
		wait   = "2026-12-30T10:00:00Z [orchestrator] the factory is waiting for the board: #7"
		block  = "2026-12-30T10:00:00Z [orchestrator] ✗ PR #7: blocked for the board"
		warn   = "⚠ agent had no effect on the roadmap: attempt 1 of 3"
		huge   = "✗ developer failed (x). Pausing 99999999999999999999s."
		waited = "the factory is waiting for the board: #7"
		failed = "✗ developer failed (x). Pausing 1800s."
	)
	waiting := Status{State: Waiting, Detail: "#7", Since: at(0)}
	tests := []struct {
		name  string
		lines []string
		want  Status
	}{
		{"no line", nil, Status{State: Unknown}},
		{"nothing recognised", []string{
			"",
			"listening on :8080",
			"2026-12-30T10:00:00Z [orchestrator] tick failed, carrying on at the next one",
			"2026-13-99T10:00:00Z [orchestrator] nothing to do",
			"echo 2026-12-30T10:00:00Z [orchestrator] nothing to do",
		}, Status{State: Unknown}},
		{"unknown messages change nothing", []string{work, "2026-12-30T10:05:00Z [orchestrator] hello", "noise"},
			Status{State: Working, Step: "developer", Detail: "build", Since: at(0)}},
		{"last line wins", []string{work, "2026-12-30T10:05:00Z [orchestrator] ✓ developer (log: x)"},
			Status{State: Idle, Step: "developer", Since: at(5)}},
		{"repeats do not reset since", []string{wait, "2026-12-30T10:05:00Z [orchestrator] " + waited}, waiting},
		{"repeats of a named step do not reset since", []string{
			"2026-12-30T10:00:00Z [orchestrator] factory:halt issue open: paused",
			"2026-12-30T10:05:00Z [orchestrator] factory:halt issue open: paused",
		}, Status{State: Paused, Step: "halt", Since: at(0)}},
		{"a new step resets since", []string{work, "2026-12-30T10:05:00Z [orchestrator] → reviewer: review"},
			Status{State: Working, Step: "reviewer", Detail: "review", Since: at(5)}},
		{"a line without a step stays in the same one", []string{block, "2026-12-30T10:05:00Z [orchestrator] " + waited},
			Status{State: Waiting, Step: "PR #7", Detail: "#7", Since: at(0), LastError: "✗ PR #7: blocked for the board", LastErrorAt: at(0)}},
		{"the same step after a line without one", []string{
			block,
			"2026-12-30T10:05:00Z [orchestrator] " + waited,
			"2026-12-30T10:06:00Z [orchestrator] ✗ PR #7: blocked for the board",
		}, Status{State: Waiting, Step: "PR #7", Detail: "✗ PR #7: blocked for the board", Since: at(0), LastError: "✗ PR #7: blocked for the board", LastErrorAt: at(6)}},
		{"idle keeps an earlier waiting", []string{
			wait,
			"2026-12-30T10:05:00Z [orchestrator] the factory is idle: roadmap complete",
			"2026-12-30T10:06:00Z [orchestrator] nothing to do",
		}, waiting},
		{"idle replaces any other state", []string{
			"2026-12-30T10:00:00Z [orchestrator] " + warn,
			"2026-12-30T10:01:00Z [orchestrator] → developer: build",
			"2026-12-30T10:05:00Z [orchestrator] nothing to do",
		}, Status{State: Idle, Since: at(5), LastError: warn, LastErrorAt: at(0)}},
		{"work ends a waiting", []string{wait, "2026-12-30T10:05:00Z [orchestrator] → developer: build"},
			Status{State: Working, Step: "developer", Detail: "build", Since: at(5)}},
		{"the last error is remembered", []string{
			"2026-12-30T10:00:00Z [orchestrator] " + warn,
			"2026-12-30T10:05:00Z [orchestrator] → developer: build",
		}, Status{State: Working, Step: "developer", Detail: "build", Since: at(5), LastError: warn, LastErrorAt: at(0)}},
		{"a pause too long to represent has no retry time", []string{"2026-12-30T10:00:00Z [orchestrator] " + huge},
			Status{State: Failed, Step: "developer", Detail: huge, Since: at(0), LastError: huge, LastErrorAt: at(0)}},
		{"a retry time past year 9999 is dropped", []string{"9999-12-31T23:59:59Z [orchestrator] " + failed},
			Status{State: Failed, Step: "developer", Detail: failed, LastError: failed,
				Since: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), LastErrorAt: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)}},
		{"a time JSON cannot encode is not read", []string{
			work,
			"2026-12-30T10:05:00+24:00 [orchestrator] nothing to do",
			"2026-12-30T10:05:00-24:00 [orchestrator] nothing to do",
			"2026-12-30T10:05:00+23:60 [orchestrator] nothing to do",
		}, Status{State: Working, Step: "developer", Detail: "build", Since: at(0)}},
		{"carriage return from a TTY", []string{work + "\r"},
			Status{State: Working, Step: "developer", Detail: "build", Since: at(0)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Parse(plain(tt.lines...)); !sameStatus(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// sameStatus compares all but the pipeline, which pipeline_test.go covers.
func sameStatus(got, want Status) bool {
	got.Pipeline, got.Stage = nil, ""
	return reflect.DeepEqual(got, want)
}
