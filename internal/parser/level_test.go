package parser

import (
	"testing"
	"time"
)

func TestLevel(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	const head = "2026-12-30T10:00:00Z [orchestrator] "
	tests := []struct{ name, text, want string }{
		{"a mission", head + "→ developer: go", "step"},
		{"gates", head + "gates on PR #1 (abc)", "step"},
		{"a merge", head + "✓ PR #1 merged", "step"},
		{"a failure", head + "✗ reviewer failed (exit status 1). Pausing 900s. See the log.", "error"},
		{"a failure no rule reads", head + "✗ something else", "error"},
		{"a warning", head + "⚠ developer had no effect on PR #1: none", "warning"},
		{"an unknown message", head + "hello", ""},
		{"a generic step", `::factowatch:: {"state":"working"}`, "step"},
		{"a generic failure", `::factowatch:: {"state":"failed"}`, "error"},
		{"a generic line that says nothing", `::factowatch:: {"state":"dancing"}`, ""},
		{"output of an agent", "✗ 2 tests failed", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Level(Line{At: at, Text: tt.text}); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
