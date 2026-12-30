package factory

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/parser"
)

var (
	start   = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	working = logLines("2026-12-30T10:00:00Z [orchestrator] → developer: build it")
)

// logLines is a log whose lines Docker dated at start.
func logLines(texts ...string) []parser.Line {
	lines := make([]parser.Line, len(texts))
	for i, text := range texts {
		lines[i] = parser.Line{At: start, Text: text}
	}
	return lines
}

type fake struct {
	containers []docker.Container
	logs       []parser.Line
	listErr    error
	logsErr    error
}

func (f fake) Containers(context.Context) ([]docker.Container, error) { return f.containers, f.listErr }
func (f fake) Logs(context.Context, string) ([]parser.Line, error)    { return f.logs, f.logsErr }

func list(t *testing.T, src fake, after time.Duration) []Factory {
	t.Helper()
	w := Watcher{Source: src, Watch: []string{"named"}, StuckAfter: 45 * time.Minute,
		Now: func() time.Time { return start.Add(after) }}
	got, err := w.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestDetectionAndName(t *testing.T) {
	const project = "com.docker.compose.project"
	tests := []struct {
		name      string
		container string
		labels    map[string]string
		logs      []parser.Line
		want      string // display name, empty when not a factory
	}{
		{"plain container", "db", nil, logLines("ready"), ""},
		{"label", "db", map[string]string{"factowatch.enable": "true"}, nil, "db"},
		{"label not true", "db", map[string]string{"factowatch.enable": "false"}, nil, ""},
		{"watched", "named", nil, nil, "named"},
		{"recognised log", "db", nil, working, "db"},
		{"generic protocol", "db", nil, logLines(`::factowatch:: {"state":"idle"}`), "db"},
		{"compose project", "db", map[string]string{project: "shop"}, working, "shop"},
		{"name label", "db", map[string]string{project: "shop", "factowatch.name": "Shop"}, working, "Shop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := list(t, fake{
				containers: []docker.Container{{ID: "a", Name: tt.container, State: "running", Labels: tt.labels}},
				logs:       tt.logs,
			}, 0)
			name := ""
			if len(got) == 1 {
				name = got[0].Name
			}
			if name != tt.want {
				t.Errorf("got %+v, want %q", got, tt.want)
			}
		})
	}
}

func TestState(t *testing.T) {
	checking := logLines("2026-12-30T10:00:00Z [orchestrator] gates on PR #3 (abc)")
	waiting := logLines("2026-12-30T10:00:00Z [orchestrator] the factory is waiting for the board: PR #3")
	tests := []struct {
		name   string
		docker string
		label  string // factowatch.stuck-after
		logs   []parser.Line
		after  time.Duration
		want   parser.State
	}{
		{"working", "running", "", working, 45 * time.Minute, parser.Working},
		{"stuck working", "running", "", working, 46 * time.Minute, Stuck},
		{"stuck checking", "running", "", checking, 46 * time.Minute, Stuck},
		{"waiting is never stuck", "running", "", waiting, 24 * time.Hour, parser.Waiting},
		{"shorter label", "running", "5m", working, 6 * time.Minute, Stuck},
		{"longer label", "running", "2h", working, time.Hour, parser.Working},
		{"unreadable label", "running", "soon", working, 46 * time.Minute, Stuck},
		{"negative label", "running", "-1m", working, time.Minute, parser.Working},
		{"no log yet", "running", "", nil, 0, parser.Unknown},
		{"exited", "exited", "", working, time.Hour, Down},
		{"restarting", "restarting", "", working, 0, Down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := list(t, fake{
				containers: []docker.Container{{ID: "a", Name: "named", State: tt.docker,
					Labels: map[string]string{"factowatch.stuck-after": tt.label}}},
				logs: tt.logs,
			}, tt.after)
			if len(got) != 1 || got[0].State != tt.want {
				t.Errorf("got %+v, want %s", got, tt.want)
			}
		})
	}
}

func TestDownForgetsTheStep(t *testing.T) {
	logs := append(logLines("2026-12-30T10:00:00Z [orchestrator] ✗ PR #3 sent back to changes-requested"), working...)
	got := list(t, fake{containers: []docker.Container{{Name: "c", State: "exited"}}, logs: logs}, 0)
	want := []Factory{{Name: "c", Container: "c", Status: parser.Status{
		State: Down, LastError: "✗ PR #3 sent back to changes-requested",
		LastErrorAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestUnreadableLogs(t *testing.T) {
	got := list(t, fake{
		containers: []docker.Container{{Name: "other", State: "running"}, {Name: "named", State: "running"}},
		logsErr:    errors.New("logs of x: no driver"),
	}, 0)
	want := []Factory{{Name: "named", Container: "named", Status: parser.Status{
		State: parser.Unknown, LastError: "logs of x: no driver"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// An unreadable log replaces the error: its date must not stay with the new one.
func TestUnreadableLogsHaveNoErrorDate(t *testing.T) {
	got := list(t, fake{
		containers: []docker.Container{{Name: "named", State: "running"}},
		logs:       logLines("2026-12-30T10:00:00Z [orchestrator] ✗ PR #3 sent back to changes-requested"),
		logsErr:    errors.New("logs of x: cut short"),
	}, 0)
	if len(got) != 1 || got[0].LastError != "logs of x: cut short" || !got[0].LastErrorAt.IsZero() {
		t.Errorf("got %+v", got)
	}
}

func TestListFailures(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	down := errors.New("no daemon")
	tests := []struct {
		name string
		ctx  context.Context
		src  fake
		want error
	}{
		{"no daemon", context.Background(), fake{listErr: down}, down},
		{"gave up", cancelled, fake{containers: []docker.Container{{}}, logsErr: context.Canceled}, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := Watcher{Source: tt.src, Now: time.Now}
			if _, err := w.List(tt.ctx); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestOrder(t *testing.T) {
	enabled := map[string]string{"factowatch.enable": "true"}
	var containers []docker.Container
	for _, name := range []string{"e-working", "d-waiting", "c-idle", "b-failed", "a-idle", "f-stuck"} {
		containers = append(containers, docker.Container{ID: name, Name: name, State: "running", Labels: enabled})
	}
	line := func(message string) []parser.Line { return logLines("2026-12-30T10:00:00Z [orchestrator] " + message) }
	src := byID{containers, map[string][]parser.Line{
		"e-working": line("→ developer: build"),
		"d-waiting": line("the factory is waiting for the board: PR #3"),
		"c-idle":    line("nothing to do"),
		"b-failed":  line("✗ developer failed (exit 1). Pausing 60s. ..."),
		"a-idle":    line("nothing to do"),
		"f-stuck":   logLines("2026-12-30T08:00:00Z [orchestrator] → developer: build"),
	}}
	w := Watcher{Source: src, StuckAfter: time.Hour, Now: func() time.Time { return start }}
	got, err := w.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
	}
	want := []string{"f-stuck", "b-failed", "d-waiting", "a-idle", "c-idle", "e-working"}
	if !slices.Equal(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

// byID is a Source in which each container has its own log.
type byID struct {
	containers []docker.Container
	logs       map[string][]parser.Line
}

func (b byID) Containers(context.Context) ([]docker.Container, error)   { return b.containers, nil }
func (b byID) Logs(_ context.Context, id string) ([]parser.Line, error) { return b.logs[id], nil }

// The last error of a stopped factory still names pull requests to link to.
func TestDownKeepsTheRepository(t *testing.T) {
	logs := logLines("2026-12-30T10:00:00Z [orchestrator] starting (repo=o/r, wip=1)")
	got := list(t, fake{containers: []docker.Container{{Name: "c", State: "exited"}}, logs: logs}, 0)
	if len(got) != 1 || got[0].Repo != "o/r" {
		t.Errorf("got %+v, want the repository o/r", got)
	}
}
