package parser

import (
	"fmt"
	"testing"
	"time"
)

// The repository ends up in links: only the owner/name form of GitHub is kept.
func TestRepository(t *testing.T) {
	start := func(repo string) string { return "starting (repo=" + repo + ", wip=1)" }
	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		{"never said", []string{"gates on PR #7 (603c91a)"}, ""},
		{"said at start", []string{start("EnO33/factowatch")}, "EnO33/factowatch"},
		{"dots, dashes and underscores", []string{start("a-b/c.d_e-f")}, "a-b/c.d_e-f"},
		{"a name starting with a dot", []string{start("o/.github")}, "o/.github"},
		{"kept by later lines", []string{start("o/r"), "nothing to do"}, "o/r"},
		{"the last start wins", []string{start("o/r"), start("o/s")}, "o/s"},
		{"an unreadable start forgets", []string{start("o/r"), start("")}, ""},
		{"a URL", []string{start("https://evil.example/r")}, ""},
		{"a host", []string{start("evil.example/o/r")}, ""},
		{"no owner", []string{start("r")}, ""},
		{"parent as owner", []string{start("../r")}, ""},
		{"parent as name", []string{start("o/..")}, ""},
		{"current as name", []string{start("o/.")}, ""},
		{"a query", []string{start("o/r?x=1")}, ""},
		{"a fragment", []string{start("o/r#x")}, ""},
		{"an escape", []string{start("o/%2e%2e")}, ""},
		{"a backslash", []string{start(`o\r/s`)}, ""},
		{"a space", []string{start("o/r s")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := make([]Line, len(tt.lines))
			for i, text := range tt.lines {
				lines[i] = stamped(i, fmt.Sprintf("%s [orchestrator] %s", at(i).Format(time.RFC3339), text))
			}
			if got := Parse(lines).Repo; got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
