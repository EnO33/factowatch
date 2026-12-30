package parser

import "testing"

// stamped is a line as Docker dates it, m minutes after ten.
func stamped(m int, text string) Line { return Line{At: at(m), Text: text} }

func TestGeneric(t *testing.T) {
	const work = `::factowatch:: {"state":"working","step":"reviewer","detail":"PR #12"}`
	working := Status{State: Working, Step: "reviewer", Detail: "PR #12", Since: at(0)}
	unknown := Status{State: Unknown}
	tests := []struct {
		name  string
		lines []Line
		want  Status
	}{
		{"the line of the specification", []Line{stamped(0, work)}, working},
		{"from a TTY", []Line{stamped(0, work+"\r")}, working},
		{"state alone", []Line{stamped(0, `::factowatch:: {"state":"idle"}`)}, Status{State: Idle, Since: at(0)}},
		{"checking", []Line{stamped(0, `::factowatch:: {"state":"checking"}`)}, Status{State: Checking, Since: at(0)}},
		{"paused", []Line{stamped(0, `::factowatch:: {"state":"paused"}`)}, Status{State: Paused, Since: at(0)}},
		{"a failure is the last error", []Line{
			stamped(0, `::factowatch:: {"state":"failed","detail":"tests red"}`),
			stamped(5, work),
		}, Status{State: Working, Step: "reviewer", Detail: "PR #12", Since: at(5), LastError: "tests red", LastErrorAt: at(0)}},
		{"repeats do not reset since", []Line{stamped(0, work), stamped(5, work)}, working},
		{"a new step resets since", []Line{stamped(0, work), stamped(5, `::factowatch:: {"state":"working","step":"qa"}`)},
			Status{State: Working, Step: "qa", Since: at(5)}},
		{"idle answers a waiting", []Line{
			stamped(0, `::factowatch:: {"state":"waiting"}`),
			stamped(5, `::factowatch:: {"state":"idle"}`),
		}, Status{State: Idle, Since: at(5)}},
		{"both protocols fold together", []Line{
			stamped(0, "2026-12-30T10:00:00Z [orchestrator] → developer: build"),
			stamped(5, `::factowatch:: {"state":"idle"}`),
		}, Status{State: Idle, Since: at(5)}},
		{"not at the start of the line", []Line{stamped(0, "echo '"+work+"'")}, unknown},
		{"not JSON", []Line{stamped(0, "::factowatch:: working")}, unknown},
		{"text after the object", []Line{stamped(0, work+" done")}, unknown},
		{"wrong type", []Line{stamped(0, `::factowatch:: {"state":"working","step":3}`)}, unknown},
		{"no state", []Line{stamped(0, `::factowatch:: {"step":"qa"}`)}, unknown},
		{"a derived state", []Line{stamped(0, `::factowatch:: {"state":"stuck"}`)}, unknown},
		{"an invented state", []Line{stamped(0, `::factowatch:: {"state":"<b>"}`)}, unknown},
		{"no Docker timestamp", []Line{{Text: work}}, unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Parse(tt.lines); !sameStatus(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
