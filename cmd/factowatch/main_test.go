package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
			config{"127.0.0.1:9000", "/tmp/d.sock", []string{"a", "b"}, time.Hour, false, false}, nil},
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
			cfg, err := parseFlags(tt.args, io.Discard)
			if !errors.Is(err, tt.err) || !reflect.DeepEqual(cfg, tt.want) {
				t.Errorf("got %+v, %v, want %+v, %v", cfg, err, tt.want, tt.err)
			}
		})
	}
}

// The handler of the command, reading a fake Docker with two factories that
// show themselves and one that only --watch names.
func TestFactoriesFromDocker(t *testing.T) {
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
	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	fake.Listener.Close()
	fake.Listener = ln
	fake.Start()
	t.Cleanup(fake.Close)

	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/factories", nil)
	rec := httptest.NewRecorder()
	handler(context.Background(), config{dockerSock: socket, watch: []string{"db"}, stuckAfter: time.Hour}).ServeHTTP(rec, req)
	const want = `[{"name":"db","container":"db","state":"unknown"},` +
		`{"name":"one","container":"one","state":"idle","since":"2026-12-30T10:00:00Z"},` +
		`{"name":"shell","container":"shell","state":"paused","step":"build","since":"2026-12-30T11:00:00Z"},` +
		`{"name":"two","container":"two","state":"down"}]` + "\n"
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("got %d %s, want %s", rec.Code, rec.Body, want)
	}
}

// With --demo the socket is never opened: this one does not exist.
func TestFactoriesOfTheDemo(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/factories", nil)
	rec := httptest.NewRecorder()
	handler(context.Background(), config{demo: true, dockerSock: "/nonexistent", stuckAfter: time.Hour}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"stuck"`) {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

// The write routes follow the configuration: a GET is refused where the route
// exists and unknown where it does not.
func TestActionsFollowTheFlag(t *testing.T) {
	for actions, want := range map[bool]int{false: http.StatusNotFound, true: http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/actions/check", nil)
		rec := httptest.NewRecorder()
		handler(context.Background(), config{demo: true, actions: actions}).ServeHTTP(rec, req)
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
	go func() { done <- serve(ctx, ln, handler(context.Background(), config{})) }()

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
	if err := serve(context.Background(), ln, handler(context.Background(), config{})); !errors.Is(err, net.ErrClosed) {
		t.Errorf("got %v, want %v", err, net.ErrClosed)
	}
}

func TestRunRejectsBadAddress(t *testing.T) {
	err := run(context.Background(), []string{"--listen", "nonsense"}, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "listen: ") {
		t.Errorf("got %v", err)
	}
}
