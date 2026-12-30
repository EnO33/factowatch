package parser

import "strings"

// Level says how a log line stands out: "error", "warning", "step" for another
// line a parser reads, or "" for the rest.
func Level(line Line) string {
	if said, ok := generic(line.Text, line.At, Unknown, ""); ok {
		if said.State == Failed {
			return "error"
		}
		return "step"
	}
	if parts := orchestratorLine.FindStringSubmatch(line.Text); parts != nil {
		switch {
		case strings.HasPrefix(parts[2], "✗"):
			return "error"
		case strings.HasPrefix(parts[2], "⚠"):
			return "warning"
		}
	}
	if _, ok := orchestrator(line.Text, Unknown); ok {
		return "step"
	}
	return ""
}
