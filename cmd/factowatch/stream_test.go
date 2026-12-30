package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Closing the event stream of the page closes the stream of the daemon, and a
// stream left open does not hold up the shutdown.
func TestClosingTheStreamClosesDocker(t *testing.T) {
	tests := []struct {
		name  string
		leave func(res *http.Response, stop context.CancelFunc)
	}{
		{"the page leaves", func(res *http.Response, _ context.CancelFunc) { res.Body.Close() }},
		{"the server stops", func(_ *http.Response, stop context.CancelFunc) { stop() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.TempDir can exceed the length a socket path is limited to.
			dir, err := os.MkdirTemp("", "fw")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
			socket := filepath.Join(dir, "docker.sock")
			unix, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			closed := make(chan struct{})
			fake := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/containers/json":
					_, _ = io.WriteString(w, `[{"Id":"a","Names":["/one"],"State":"running",
						"Labels":{"factowatch.enable":"true"}}]`)
				case r.URL.Query().Get("follow") == "1":
					_, _ = io.WriteString(w, "2026-12-30T10:00:00Z hello\n")
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					close(closed)
				}
			}))
			fake.Listener.Close()
			fake.Listener = unix
			fake.Start()
			t.Cleanup(fake.Close)

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			done := make(chan error, 1)
			go func() { done <- serve(ctx, ln, handled(t, ctx, config{dockerSock: socket})) }()

			client := &http.Client{Timeout: 10 * time.Second}
			res, err := client.Get("http://" + ln.Addr().String() + "/api/factories/one/logs")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			line, err := bufio.NewReader(res.Body).ReadString('\n')
			if want := `data: {"at":"2026-12-30T10:00:00Z","text":"hello"}` + "\n"; err != nil || line != want {
				t.Fatalf("got %q, %v", line, err)
			}
			tt.leave(res, stop)
			select {
			case <-closed:
			case <-time.After(3 * time.Second):
				t.Fatal("the stream of the daemon stayed open")
			}
			stop()
			if err := <-done; err != nil {
				t.Errorf("serve: %v", err)
			}
		})
	}
}
