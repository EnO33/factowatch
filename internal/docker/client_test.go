package docker

import (
	"context"
	"encoding/binary"
	"errors"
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

	"github.com/EnO33/factowatch/internal/parser"
)

// fakeDocker serves h on a unix socket, as the Engine does, and returns a client of it.
func fakeDocker(t *testing.T, h http.HandlerFunc) *Client {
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
	srv := httptest.NewUnstartedServer(h)
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return New(socket)
}

// reply answers every request with the same response.
func reply(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// frame is one frame of a multiplexed stream.
func frame(stream byte, payload string) string {
	header := []byte{stream, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
	return string(header) + payload
}

func TestContainers(t *testing.T) {
	client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Method + " " + r.URL.String(); got != "GET /containers/json?all=1" {
			t.Errorf("request %q", got)
		}
		_, _ = io.WriteString(w, `[
			{"Id":"aaa","Names":["/web/db","/db"],"State":"running","Labels":{"factowatch.enable":"true"},"Image":"x"},
			{"Id":"bbb","Names":[],"State":"exited","Labels":null}
		]`)
	})
	got, err := client.Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Container{
		{ID: "aaa", Name: "db", State: "running", Labels: map[string]string{"factowatch.enable": "true"}},
		{ID: "bbb", State: "exited"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLogs(t *testing.T) {
	const (
		raw   = "application/vnd.docker.raw-stream"
		muxed = "application/vnd.docker.multiplexed-stream"
	)
	tests := []struct {
		name, contentType, body string
		want                    []string
	}{
		{"no log", muxed, "", nil},
		{"tty", raw, "one\r\ntwo\r\n", []string{"one\r", "two\r"}},
		{"unfinished last line", raw, "one\ntwo", []string{"one", "two"}},
		{"empty line", raw, "one\n\ntwo\n", []string{"one", "", "two"}},
		{"multiplexed", muxed, frame(1, "out\n") + frame(2, "err\n"), []string{"out", "err"}},
		{"a line split over frames", muxed, frame(1, "he") + frame(1, "llo\nbye\n"), []string{"hello", "bye"}},
		{"a long frame", muxed, frame(1, strings.Repeat("x", 70000)+"\n"), []string{strings.Repeat("x", 70000)}},
		{"a tty line that looks like a header", raw, frame(1, "a\n"), []string{strings.TrimSuffix(frame(1, "a\n"), "\n")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.Method + " " + r.URL.String(); got != "GET /containers/a%2Fb%3F/logs?tail=500&stderr=1&stdout=1&timestamps=1" {
					t.Errorf("request %q", got)
				}
				reply(http.StatusOK, tt.contentType, tt.body)(w, r)
			})
			got, err := client.Logs(context.Background(), "a/b?")
			if err != nil {
				t.Fatal(err)
			}
			var want []parser.Line
			for _, text := range tt.want {
				want = append(want, parser.Line{Text: text})
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestLogTimestamps(t *testing.T) {
	const stamp = "2026-12-30T10:00:00.000000001Z"
	at := time.Date(2026, 12, 30, 10, 0, 0, 1, time.UTC)
	client := fakeDocker(t, reply(http.StatusOK, "application/vnd.docker.raw-stream",
		stamp+" a b\r\n"+stamp+" \nnot dated\n"))
	got, err := client.Logs(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	want := []parser.Line{{At: at, Text: "a b\r"}, {At: at}, {Text: "not dated"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestErrors(t *testing.T) {
	const muxed = "application/vnd.docker.multiplexed-stream"
	containers := func(c *Client) error { _, err := c.Containers(context.Background()); return err }
	logs := func(c *Client) error { _, err := c.Logs(context.Background(), "aaa"); return err }
	tests := []struct {
		name    string
		handler http.HandlerFunc
		call    func(*Client) error
		want    string
	}{
		{"daemon message", reply(404, "application/json", `{"message":"No such container: aaa"}`), logs,
			"logs of aaa: 404 Not Found: No such container: aaa"},
		{"status without a message", reply(500, "text/plain", "boom"), containers,
			"list containers: 500 Internal Server Error"},
		{"not JSON", reply(200, "application/json", "{"), containers, "list containers: unexpected end of JSON input"},
		{"truncated header", reply(200, muxed, "\x01\x00\x00"), logs, "logs of aaa: unexpected EOF"},
		{"truncated frame", reply(200, muxed, frame(1, "hello")[:10]), logs, "logs of aaa: unexpected EOF"},
		{"header without its frame", reply(200, muxed, frame(1, "hello")[:8]), logs, "logs of aaa: unexpected EOF"},
		{"error inside the stream", reply(200, muxed, frame(1, "a\n")+frame(3, "disk gone")), logs,
			"logs of aaa: daemon: disk gone"},
		{"answer too large", reply(200, "application/vnd.docker.raw-stream", strings.Repeat("x", maxBody+1)), logs,
			"logs of aaa: answer larger than 16 MiB"},
		{"frame too large", reply(200, muxed, "\x01\x00\x00\x00\xff\xff\xff\xff"), logs,
			"logs of aaa: unexpected EOF"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call(fakeDocker(t, tt.handler))
			if err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestNoDaemon(t *testing.T) {
	_, err := New(filepath.Join(t.TempDir(), "none.sock")).Containers(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "list containers: ") {
		t.Errorf("got %v", err)
	}
}

func TestFollow(t *testing.T) {
	const (
		raw   = "application/vnd.docker.raw-stream"
		muxed = "application/vnd.docker.multiplexed-stream"
	)
	tests := []struct {
		name, contentType, body string
		status                  int
		want                    []string
		fails                   string
	}{
		{"no log", muxed, "", 200, nil, ""},
		{"tty", raw, "one\r\ntwo", 200, []string{"one", "two"}, ""},
		{"a line split over frames", muxed, frame(1, "he") + frame(2, "llo\nbye\n"), 200, []string{"hello", "bye"}, ""},
		{"truncated", muxed, frame(1, "a\n") + "\x01", 200, []string{"a"}, "follow aaa: unexpected EOF"},
		{"daemon error", muxed, frame(3, "disk gone"), 200, nil, "follow aaa: daemon: disk gone"},
		{"line too long", raw, strings.Repeat("x", maxLine+1), 200, nil, "follow aaa: bufio.Scanner: token too long"},
		{"refused", "application/json", `{"message":"gone"}`, 404, nil, "follow aaa: 404 Not Found: gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
				want := "GET /containers/aaa/logs?follow=1&tail=200&stderr=1&stdout=1&timestamps=1"
				if got := r.Method + " " + r.URL.String(); got != want {
					t.Errorf("request %q", got)
				}
				reply(tt.status, tt.contentType, tt.body)(w, r)
			})
			var got []string
			err := client.Follow(context.Background(), "aaa", func(l parser.Line) error {
				got = append(got, l.Text)
				return nil
			})
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if failed := err != nil; failed != (tt.fails != "") || failed && err.Error() != tt.fails {
				t.Errorf("got %v, want %q", err, tt.fails)
			}
		})
	}
}

// A line is given as soon as it is written, and the stream lasts past the
// timeout of the other calls until the caller gives up.
func TestFollowIsLive(t *testing.T) {
	closed := make(chan struct{})
	client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "2026-12-30T10:00:00Z first\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	})
	if client.stream.Timeout != 0 {
		t.Errorf("a followed stream would end after %v", client.stream.Timeout)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got parser.Line
	err := client.Follow(ctx, "aaa", func(l parser.Line) error {
		got = l
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || got.Text != "first" || got.At.IsZero() {
		t.Errorf("got %+v, %v", got, err)
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the stream of the daemon stayed open")
	}
}

// The history is asked from a time, which the daemon takes in whole seconds.
func TestHistory(t *testing.T) {
	tests := []struct {
		name  string
		since time.Time
		want  string
	}{
		{"since a time", time.Unix(1700000000, 5e8), "1700000000"},
		{"before 1970", time.Unix(-5, 0), "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
				want := "GET /containers/aaa/logs?since=" + tt.want + "&tail=10000&stderr=1&stdout=1&timestamps=1"
				if got := r.Method + " " + r.URL.String(); got != want {
					t.Errorf("got %s, want %s", got, want)
				}
				w.Header().Set("Content-Type", multiplexed)
				_, _ = io.WriteString(w, frame(1, "2026-12-30T10:00:00Z a\n"))
			})
			lines, err := client.History(context.Background(), "aaa", tt.since)
			if err != nil || len(lines) != 1 || lines[0].Text != "a" {
				t.Errorf("got %v, %v", lines, err)
			}
		})
	}
}

func TestHistoryTooLarge(t *testing.T) {
	var asked []string
	client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		tail := r.URL.Query().Get("tail")
		asked = append(asked, tail)
		if tail != "2500" {
			_, _ = io.WriteString(w, strings.Repeat("x", maxBody+1))
			return
		}
		_, _ = io.WriteString(w, "2026-12-30T10:00:00Z a\n")
	})
	lines, err := client.History(context.Background(), "aaa", time.Unix(0, 0))
	if err != nil || len(lines) != 1 || lines[0].Text != "a" {
		t.Errorf("got %d lines, %v", len(lines), err)
	}
	if want := []string{"10000", "5000", "2500"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked for %v, want %v", asked, want)
	}
}

func TestActions(t *testing.T) {
	var got []string
	status := http.StatusNoContent
	client := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(status)
		if status >= 400 {
			_, _ = io.WriteString(w, `{"message":"cannot"}`)
		}
	})
	actions := map[string]func(context.Context, string) error{
		"pause": client.Pause, "unpause": client.Unpause, "restart": client.Restart,
		"stop": client.Stop, "start": client.Start,
	}
	for name, act := range actions {
		// 304: the container already is as asked (ContainerStart, ContainerStop).
		for _, code := range []int{http.StatusNoContent, http.StatusNotModified, http.StatusInternalServerError} {
			got, status = nil, code
			err := act(context.Background(), "a/b")
			if want := "POST /containers/a%2Fb/" + name; len(got) != 1 || got[0] != want {
				t.Errorf("%s: sent %q, want %q", name, got, want)
			}
			var refused *StatusError
			switch {
			case code < 400 && err != nil:
				t.Errorf("%s: %d is an error: %v", name, code, err)
			case code >= 400 && (!errors.As(err, &refused) || refused.Code != code || !strings.Contains(err.Error(), "cannot")):
				t.Errorf("%s: %d gives %v", name, code, err)
			}
		}
	}
}
