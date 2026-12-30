package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseFlags(t *testing.T) {
	defaults := config{listen: "127.0.0.1:8090", dockerSock: "/var/run/docker.sock", stuckAfter: 45 * time.Minute}
	demo := defaults
	demo.demo = true
	allowed := defaults
	allowed.actions = true
	tests := []struct {
		name string
		env  string
		args []string
		want config
		err  error
	}{
		{"defaults", "", nil, defaults, nil},
		{"all flags", "", []string{"--listen", "127.0.0.1:9000", "--docker-sock", "/tmp/d.sock",
			"--stuck-after", "1h", "--watch", "a", "--watch", "b"},
			config{"127.0.0.1:9000", "/tmp/d.sock", []string{"a", "b"}, time.Hour, false, false, nil}, nil},
		{"demo", "", []string{"--demo"}, demo, nil},
		{"actions by flag", "", []string{"--allow-actions"}, allowed, nil},
		{"actions by environment", "1", nil, allowed, nil},
		{"actions only for 1", "true", nil, defaults, nil},
		{"flag over environment", "1", []string{"--allow-actions=false"}, defaults, nil},
		{"help", "", []string{"-h"}, config{}, flag.ErrHelp},
		{"unknown flag", "", []string{"--nope"}, config{}, errUsage},
		{"stray argument", "", []string{"serve"}, config{}, errUsage},
		{"no delay", "", []string{"--stuck-after", "0s"}, config{}, errUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FACTOWATCH_ALLOW_ACTIONS", tt.env)
			t.Setenv("FACTOWATCH_REPOS", "")
			cfg, err := parseFlags(tt.args, io.Discard)
			if !errors.Is(err, tt.err) || !reflect.DeepEqual(cfg, tt.want) {
				t.Errorf("got %+v, %v, want %+v, %v", cfg, err, tt.want, tt.err)
			}
		})
	}
}

// handled is the handler of cfg, which must be valid.
func handled(t *testing.T, ctx context.Context, cfg config) http.Handler {
	t.Helper()
	h, err := handler(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestRepositories(t *testing.T) {
	tests := []struct {
		name, env string
		args      []string
		want      []string
		err       error
	}{
		{"none", "", nil, nil, nil},
		{"flags", "", []string{"--repo", "a/b", "--repo", "c/d"}, []string{"a/b", "c/d"}, nil},
		{"environment and flag", " a/b, c/d ,", []string{"--repo", "e/f"}, []string{"a/b", "c/d", "e/f"}, nil},
		{"bad flag", "", []string{"--repo", "a/.."}, nil, errUsage},
		{"bad environment", "a/b https://github.com/c/d", nil, nil, errUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FACTOWATCH_REPOS", tt.env)
			cfg, err := parseFlags(tt.args, io.Discard)
			if !errors.Is(err, tt.err) || !slices.Equal(cfg.repos, tt.want) {
				t.Errorf("got %q, %v, want %q, %v", cfg.repos, err, tt.want, tt.err)
			}
		})
	}
	if _, err := handler(context.Background(), config{repos: []string{"nope"}}); err == nil {
		t.Error("a repository that is not one is accepted")
	}
}

// The demo halts and resumes from the routes, without any token.
func TestDemoHalts(t *testing.T) {
	h := handled(t, context.Background(), config{demo: true, actions: true, stuckAfter: time.Hour})
	body := "{}"
	ask := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost")
		req.Header.Set("X-FactoWatch-Token", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	token := captures(t, ask(http.MethodGet, "/", "").Body.String(), `name="factowatch-token" content="([^"]+)"`)[0]
	// As the page does, the request names the repository the list gives.
	listed := ask(http.MethodGet, "/api/factories", "").Body.String()
	body = `{"repo":"` + captures(t, listed, `"container":"demo-idle"[^}]*?"repo":"([^"]+)"`)[0] + `"}`
	for _, step := range []struct{ action, halted string }{{"halt", "true"}, {"resume", "false"}} {
		if rec := ask(http.MethodPost, "/api/factories/demo-idle/actions/"+step.action, token); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: got %d %s", step.action, rec.Code, rec.Body)
		}
		if got := ask(http.MethodGet, "/api/factories/demo-idle/halt", "").Body.String(); got != `{"halted":`+step.halted+"}\n" {
			t.Errorf("after %s: %s", step.action, got)
		}
	}
}

// fakeSocket serves h as Docker does, on a unix socket.
func fakeSocket(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	// t.TempDir can exceed the length a socket path is limited to.
	dir, err := os.MkdirTemp("", "fw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "docker.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewUnstartedServer(h)
	fake.Listener.Close()
	fake.Listener = ln
	fake.Start()
	t.Cleanup(fake.Close)
	return socket
}

// The handler of the command, reading a fake Docker with two factories that
// show themselves and one that only --watch names.
func TestFactoriesFromDocker(t *testing.T) {
	socket := fakeSocket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/containers/json":
			_, _ = io.WriteString(w, `[{"Id":"a","Names":["/one"],"State":"running"},
				{"Id":"b","Names":["/two"],"State":"exited","Labels":{"factowatch.enable":"true"}},
				{"Id":"c","Names":["/db"],"State":"running"},
				{"Id":"d","Names":["/shell"],"State":"running"}]`)
		case "/containers/a/logs":
			_, _ = io.WriteString(w, "2026-12-30T10:00:00.5Z 2026-12-30T10:00:00Z [orchestrator] nothing to do\n")
		case "/containers/d/logs":
			_, _ = io.WriteString(w, `2026-12-30T11:00:00.000000000Z ::factowatch:: {"state":"paused","step":"build"}`+"\n")
		default:
			_, _ = io.WriteString(w, "ready\n")
		}
	})

	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/factories", nil)
	rec := httptest.NewRecorder()
	handled(t, context.Background(), config{dockerSock: socket, watch: []string{"db"}, stuckAfter: time.Hour}).ServeHTTP(rec, req)
	const want = `[{"name":"db","container":"db","state":"unknown","actions":["pause","restart","stop"]},` +
		`{"name":"one","container":"one","state":"idle","since":"2026-12-30T10:00:00Z","actions":["pause","restart","stop"]},` +
		`{"name":"shell","container":"shell","state":"paused","step":"build","since":"2026-12-30T11:00:00Z","actions":["pause","restart","stop"]},` +
		`{"name":"two","container":"two","state":"down","actions":["start"]}]` + "\n"
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("got %d %s, want %s", rec.Code, rec.Body, want)
	}
}

// A fake Docker records every write: only the five calls, and only for the
// factory, however the request names another container.
func TestContainerActions(t *testing.T) {
	var writes []string
	state := "running"
	socket := fakeSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			writes = append(writes, r.Method+" "+r.URL.RequestURI())
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/containers/json":
			fmt.Fprintf(w, `[{"Id":"a1","Names":["/one"],"State":%q,"Labels":{"factowatch.enable":"true"}},
				{"Id":"c3","Names":["/db"],"State":%[1]q}]`, state)
		default:
			_, _ = io.WriteString(w, "ready\n")
		}
	})
	h := handled(t, context.Background(), config{dockerSock: socket, actions: true, stuckAfter: time.Hour})
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://localhost/", nil))
	token := captures(t, page.Body.String(), `name="factowatch-token" content="([^"]+)"`)[0]

	states := map[string]string{"pause": "running", "unpause": "paused", "restart": "running", "stop": "running", "start": "exited"}
	var want []string
	for _, action := range []string{"pause", "unpause", "restart", "stop", "start", "kill", "remove"} {
		state = states[action]
		for _, id := range []string{"one", "db", "c3", "a1", "one%2F..%2Fdb"} {
			req := httptest.NewRequest(http.MethodPost, "http://localhost/api/factories/"+id+"/actions/"+action, nil)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://localhost")
			req.Header.Set("X-FactoWatch-Token", token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			status := http.StatusNotFound
			if id == "one" && states[action] != "" {
				status, want = http.StatusNoContent, append(want, "POST /containers/a1/"+action)
			}
			if rec.Code != status {
				t.Errorf("%s %s: got %d, want %d", action, id, rec.Code, status)
			}
		}
	}
	if !slices.Equal(writes, want) {
		t.Errorf("Docker received %q, want %q", writes, want)
	}
}

// With --demo the socket is never opened: this one does not exist.
func TestFactoriesOfTheDemo(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/factories", nil)
	rec := httptest.NewRecorder()
	handled(t, context.Background(), config{demo: true, dockerSock: "/nonexistent", stuckAfter: time.Hour}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"stuck"`) {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

// The write routes follow the configuration: a GET is refused where the route
// exists and unknown where it does not.
func TestActionsFollowTheFlag(t *testing.T) {
	for actions, want := range map[bool]int{false: http.StatusNotFound, true: http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/factories/demo-idle/actions/stop", nil)
		rec := httptest.NewRecorder()
		handled(t, context.Background(), config{demo: true, actions: actions}).ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("actions %t: got %d, want %d", actions, rec.Code, want)
		}
	}
}

func TestServeUntilCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln, handled(t, context.Background(), config{})) }()

	res, err := http.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestServeReportsListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if err := serve(context.Background(), ln, handled(t, context.Background(), config{})); !errors.Is(err, net.ErrClosed) {
		t.Errorf("got %v, want %v", err, net.ErrClosed)
	}
}

func TestRunRejectsBadAddress(t *testing.T) {
	err := run(context.Background(), []string{"--listen", "nonsense"}, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "listen: ") {
		t.Errorf("got %v", err)
	}
}

// The demo runs each action as the page does: the buttons follow the state and
// each action is in the audit lines.
func TestDemoRunsEveryAction(t *testing.T) {
	h := handled(t, context.Background(), config{demo: true, actions: true, stuckAfter: time.Hour})
	ask := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost")
		req.Header.Set("X-FactoWatch-Token", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	token := captures(t, ask(http.MethodGet, "/", "").Body.String(), `name="factowatch-token" content="([^"]+)"`)[0]
	steps := []struct{ action, then string }{
		{"pause", `"actions":["unpause"]`},
		{"unpause", `"actions":["pause","restart","stop"]`},
		{"restart", `"actions":["pause","restart","stop"]`},
		{"stop", `"actions":["start"]`},
		{"start", `"actions":["pause","restart","stop"]`},
	}
	for _, step := range steps {
		if rec := ask(http.MethodPost, "/api/factories/demo-idle/actions/"+step.action, token); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: got %d %s", step.action, rec.Code, rec.Body)
		}
		var list []json.RawMessage
		if err := json.Unmarshal(ask(http.MethodGet, "/api/factories", "").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(f json.RawMessage) bool { return strings.Contains(string(f), `"demo-idle"`) })
		if i < 0 || !strings.Contains(string(list[i]), step.then) {
			t.Errorf("after %s: %s", step.action, list)
		}
		if audit := ask(http.MethodGet, "/api/audit", "").Body.String(); !strings.Contains(audit, `"action":"`+step.action+`"`) {
			t.Errorf("no audit line for %s: %s", step.action, audit)
		}
	}
}
