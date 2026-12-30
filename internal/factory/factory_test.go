package factory

import (
	"context"
	"errors"
	"fmt"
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
	Source     // nil: no action is run on this one
	containers []docker.Container
	logs       []parser.Line
	listErr    error
	logsErr    error
}

func (f fake) Containers(context.Context) ([]docker.Container, error) { return f.containers, f.listErr }
func (f fake) Logs(context.Context, string) ([]parser.Line, error)    { return f.logs, f.logsErr }
func (f fake) History(context.Context, string, time.Time) ([]parser.Line, error) {
	return f.logs, f.logsErr
}
func (fake) Follow(context.Context, string, func(parser.Line) error) error { return nil }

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
		LastErrorAt: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}, Actions: []Action{Start}}}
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
		State: parser.Unknown, LastError: "cannot read the logs"}, Actions: []Action{Pause, Restart, Stop}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// An unreadable log replaces the error: its date must not stay with the new one.
func TestUnreadableLogsHaveNoErrorDate(t *testing.T) {
	got := list(t, fake{
		containers: []docker.Container{{Name: "named", State: "running"}},
		logs:       logLines("2026-12-30T10:00:00Z [orchestrator] ✗ PR #3 sent back to changes-requested"),
		logsErr:    fmt.Errorf("logs of x: %w", &docker.StatusError{Code: 501, Message: "secret body"}),
	}, 0)
	if len(got) != 1 || got[0].LastError != "cannot read the logs: status 501" || !got[0].LastErrorAt.IsZero() {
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
	src := byID{containers: containers, logs: map[string][]parser.Line{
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
	Source     // nil: no action is run on this one
	containers []docker.Container
	logs       map[string][]parser.Line
}

func (b byID) Containers(context.Context) ([]docker.Container, error)   { return b.containers, nil }
func (b byID) Logs(_ context.Context, id string) ([]parser.Line, error) { return b.logs[id], nil }
func (b byID) History(_ context.Context, id string, _ time.Time) ([]parser.Line, error) {
	return b.logs[id], nil
}
func (byID) Follow(context.Context, string, func(parser.Line) error) error { return nil }

// The last error of a stopped factory still names pull requests to link to.
func TestDownKeepsTheRepository(t *testing.T) {
	logs := logLines("2026-12-30T10:00:00Z [orchestrator] starting (repo=o/r, wip=1)")
	got := list(t, fake{containers: []docker.Container{{Name: "c", State: "exited"}}, logs: logs}, 0)
	if len(got) != 1 || got[0].Repo != "o/r" {
		t.Errorf("got %+v, want the repository o/r", got)
	}
}

// followed records the containers whose log is followed or read.
type followed struct {
	Source
	read, followed []string
}

func (f *followed) Logs(ctx context.Context, id string) ([]parser.Line, error) {
	f.read = append(f.read, id)
	return f.Source.Logs(ctx, id)
}

func (f *followed) Follow(_ context.Context, id string, emit func(parser.Line) error) error {
	f.followed = append(f.followed, id)
	return emit(parser.Line{Text: id})
}

// Only a detected factory can be followed, by the name of its container.
func TestTail(t *testing.T) {
	tests := []struct {
		name, ask string
		read      []string
		want      error
	}{
		{"a factory", "shop", []string{"1"}, nil},
		{"not a factory", "db", []string{"2"}, ErrUnknown},
		{"no such container", "nope", nil, ErrUnknown},
		{"the id of Docker", "1", nil, ErrUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &followed{Source: fake{containers: []docker.Container{
				{ID: "1", Name: "shop", Labels: map[string]string{"factowatch.enable": "true"}},
				{ID: "2", Name: "db"},
			}}}
			tail, err := Watcher{Source: source, Now: time.Now}.Tail(context.Background(), tt.ask)
			if !errors.Is(err, tt.want) || !slices.Equal(source.read, tt.read) || source.followed != nil {
				t.Fatalf("got %v, read %v, followed %v", err, source.read, source.followed)
			}
			if tt.want != nil {
				return
			}
			var got string
			if err := tail(context.Background(), func(l parser.Line) error { got = l.Text; return nil }); err != nil || got != "1" {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}

func TestTimelineOfAFactory(t *testing.T) {
	now := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
	log := logLines("2026-12-30T10:00:00Z [orchestrator] → developer: go")
	broken := errors.New("no log")
	tests := []struct {
		name, id, state string
		err             error
		want            error
		working         int64
	}{
		{"running", "shop", "running", nil, nil, 3600},
		{"stopped", "shop", "exited", nil, nil, 0},
		{"paused", "shop", "paused", nil, nil, 0},
		{"unreadable", "shop", "running", broken, broken, 0},
		{"unknown", "db", "running", nil, ErrUnknown, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := fake{containers: []docker.Container{{ID: "a", Name: "shop", State: tt.state,
				Labels: map[string]string{"factowatch.enable": "true"}}}, logs: log, logsErr: tt.err}
			watcher := Watcher{Source: src, Now: func() time.Time { return now }}
			got, err := watcher.Timeline(context.Background(), tt.id, now.Add(-24*time.Hour))
			if !errors.Is(err, tt.want) || got.WorkingSeconds != tt.working ||
				got.Running != (tt.state == "running" && tt.want == nil) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

// The label names the repository before the log does. It is as untrusted as a
// log: a value that is not owner/name gives no repository, so no link.
func TestRepositoryLabel(t *testing.T) {
	started := logLines("2026-12-30T10:00:00Z [orchestrator] starting (repo=o/logged, wip=1)")
	tests := []struct {
		name, state, label, want string
		logs                     []parser.Line
	}{
		{"from the log", "running", "", "o/logged", started},
		{"label over the log", "running", "o/labelled", "o/labelled", started},
		{"label alone", "running", "o/labelled", "o/labelled", nil},
		{"label of a stopped factory", "exited", "o/labelled", "o/labelled", nil},
		{"a URL", "running", "https://evil.example/r", "", started},
		{"a parent path", "running", "o/..", "", started},
		{"a query", "running", "o/r?x=1", "", started},
		{"a second line", "running", "o/r\nevil", "", started},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := list(t, fake{
				containers: []docker.Container{{Name: "named", State: tt.state,
					Labels: map[string]string{"factowatch.repo": tt.label}}},
				logs: tt.logs,
			}, 0)
			if len(got) != 1 || got[0].Repo != tt.want {
				t.Errorf("got %+v, want %q", got, tt.want)
			}
		})
	}
}

// acted records the actions asked of Docker.
type acted struct {
	Source
	state string
	calls *[]string
}

func (a acted) Containers(context.Context) ([]docker.Container, error) {
	return []docker.Container{
		{ID: "1", Name: "alpha", State: a.state, Labels: map[string]string{"factowatch.enable": "true", "factowatch.name": "Alpha"}},
		{ID: "2", Name: "database", State: a.state},
	}, nil
}
func (acted) Logs(context.Context, string) ([]parser.Line, error) { return nil, nil }
func (a acted) record(call string) error {
	*a.calls = append(*a.calls, call)
	return nil
}
func (a acted) Pause(_ context.Context, id string) error   { return a.record("pause " + id) }
func (a acted) Unpause(_ context.Context, id string) error { return a.record("unpause " + id) }
func (a acted) Restart(_ context.Context, id string) error { return a.record("restart " + id) }
func (a acted) Stop(_ context.Context, id string) error    { return a.record("stop " + id) }
func (a acted) Start(_ context.Context, id string) error   { return a.record("start " + id) }

func TestAct(t *testing.T) {
	valid := map[string][]Action{
		"running":    {Pause, Restart, Stop},
		"paused":     {Unpause},
		"restarting": {Stop},
		"exited":     {Start},
		"created":    {Start},
		"dead":       nil,
		"removing":   nil,
	}
	for state, allowed := range valid {
		var calls []string
		// The page shows the buttons the list names.
		listed, err := Watcher{Source: acted{state: state, calls: &calls}}.List(context.Background())
		if err != nil || len(listed) != 1 || !slices.Equal(listed[0].Actions, allowed) {
			t.Errorf("when %s: listed %+v, %v", state, listed, err)
		}
		for _, action := range []Action{Pause, Unpause, Restart, Stop, Start, "kill", ""} {
			var calls []string
			w := Watcher{Source: acted{state: state, calls: &calls}}
			name, err := w.Act(context.Background(), "alpha", action, Confirmed{})
			want, wantErr := []string(nil), ErrState
			if slices.Contains(allowed, action) {
				want, wantErr = []string{string(action) + " 1"}, nil
			}
			if name != "Alpha" || !errors.Is(err, wantErr) || !slices.Equal(calls, want) {
				t.Errorf("%s when %s: %q, %v, calls %q", action, state, name, err, calls)
			}
		}
	}
	for _, id := range []string{"database", "1", "nobody"} {
		var calls []string
		w := Watcher{Source: acted{state: "running", calls: &calls}}
		if _, err := w.Act(context.Background(), id, Stop, Confirmed{}); !errors.Is(err, ErrUnknown) || calls != nil {
			t.Errorf("%s: %v, calls %q", id, err, calls)
		}
	}
}

func TestPausedContainer(t *testing.T) {
	var calls []string
	list, err := Watcher{Source: acted{state: "paused", calls: &calls}}.List(context.Background())
	if err != nil || len(list) != 1 || list[0].State != parser.Paused || list[0].Detail != "container paused" {
		t.Errorf("got %+v, %v", list, err)
	}
}
