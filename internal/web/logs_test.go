package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

// tailing answers for one factory, whose log is what tail emits.
func tailing(tail factory.Tail) Opener {
	return func(_ context.Context, id string) (factory.Tail, error) {
		switch id {
		case "shop":
			return tail, nil
		case "broken":
			return nil, errors.New("secret detail")
		}
		return nil, factory.ErrUnknown
	}
}

// saying emits the lines, then ends with err.
func saying(err error, lines ...parser.Line) factory.Tail {
	return func(_ context.Context, emit func(parser.Line) error) error {
		for _, line := range lines {
			if err := emit(line); err != nil {
				return err
			}
		}
		return err
	}
}

func TestLogStream(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	const end = "event: end\ndata:\n\n"
	text := func(s string) string { return `data: {"text":"` + s + `"}` + "\n\n" }
	tests := []struct {
		name, host, path string
		tail             factory.Tail
		status           int
		body             string
	}{
		{"lines", "localhost", "shop", saying(nil, parser.Line{At: at, Text: "a\r"}, parser.Line{Text: "b"}),
			200, `data: {"at":"2026-12-30T10:00:00Z","text":"a"}` + "\n\n" + text("b") + end},
		{"colours are removed", "localhost", "shop", saying(nil, parser.Line{Text: "\x1b[1;31mred\x1b[0m \x1b]0;title\x07\x1b(Bok\x1b"}),
			200, text("red ok") + end},
		{"one byte introducers are removed", "localhost", "shop",
			saying(nil, parser.Line{Text: "\u009b31mred\u009b0m \u009d0;title\u009cok\u0085, é"}),
			200, text("red ok, é") + end},
		{"a line cannot forge an event", "localhost", "shop", saying(nil, parser.Line{Text: "a\n\nevent: end\r<b>"}),
			200, text(`a\n\nevent: end\r\u003cb\u003e`) + end},
		{"the level of a line, colours removed", "localhost", "shop",
			saying(nil, parser.Line{Text: "2026-12-30T10:00:00Z [orchestrator] \x1b[31m✗ no\x1b[0m\r"}),
			200, `data: {"text":"2026-12-30T10:00:00Z [orchestrator] ✗ no","level":"error"}` + "\n\n" + end},
		{"the stream breaks", "localhost", "shop", saying(errors.New("secret detail")),
			200, "event: broken\ndata:\n\n"},
		{"unknown factory", "localhost", "db", nil, 404, "no such factory\n"},
		{"cannot look", "localhost", "broken", nil, 502, "cannot read the logs\n"},
		{"rebound name", "evil.example", "shop", nil, 403, "host is not local\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/factories/"+tt.path+"/logs", nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			Handler(context.Background(), false, nil, tailing(tt.tail), nil).ServeHTTP(rec, req)
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tt.status, tt.body)
			}
			if kind := rec.Header().Get("Content-Type"); tt.status == 200 && kind != "text/event-stream" {
				t.Errorf("content type %q", kind)
			}
		})
	}
}

// deadlines records, for each write, how long the reader has to take it, and
// what is left of that deadline once the write is over.
type deadlines struct {
	*httptest.ResponseRecorder
	deadline time.Time
	allowed  []time.Duration
}

func (d *deadlines) SetWriteDeadline(at time.Time) error {
	d.deadline = at
	return nil
}

func (d *deadlines) Write(p []byte) (int, error) {
	d.allowed = append(d.allowed, time.Until(d.deadline))
	return d.ResponseRecorder.Write(p)
}

// io.WriteString would otherwise go around Write.
func (d *deadlines) WriteString(s string) (int, error) { return d.Write([]byte(s)) }

// A reader that stops reading is dropped: each write of a stream has a short
// deadline, lifted once it is done so that waiting for a line has none.
func TestLogStreamWriteDeadline(t *testing.T) {
	rec := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/api/factories/shop/logs", nil)
	req.Host = "localhost"
	between := func(_ context.Context, emit func(parser.Line) error) error {
		for range 2 {
			if !rec.deadline.IsZero() {
				t.Errorf("waiting for a line with the deadline %v", rec.deadline)
			}
			if err := emit(parser.Line{Text: "a"}); err != nil {
				return err
			}
		}
		return nil
	}
	Handler(context.Background(), false, nil, tailing(between), nil).ServeHTTP(rec, req)
	// The opening, two lines and the end.
	if len(rec.allowed) != 4 {
		t.Fatalf("%d writes", len(rec.allowed))
	}
	for _, left := range rec.allowed {
		if left <= 0 || left > 10*time.Second {
			t.Errorf("a write is allowed %v", left)
		}
	}
}

// A stream outlives the timeouts of the server, sends each line at once and
// ends when the server shuts down.
func TestLogStreamStaysOpen(t *testing.T) {
	more := make(chan string)
	tail := func(ctx context.Context, emit func(parser.Line) error) error {
		for {
			select {
			case text := <-more:
				if err := emit(parser.Line{Text: text}); err != nil {
					return err
				}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	shutdown, stop := context.WithCancel(context.Background())
	defer stop()
	srv := httptest.NewUnstartedServer(Handler(shutdown, false, nil, tailing(tail), nil))
	const timeout = 100 * time.Millisecond
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = timeout, timeout
	srv.Start()
	defer srv.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(srv.URL + "/api/factories/shop/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body := bufio.NewReader(res.Body)
	for _, text := range []string{"one", "two"} {
		time.Sleep(3 * timeout)
		more <- text
		got, err := body.ReadString('}')
		if err != nil || got != `data: {"text":"`+text+`"}` {
			t.Fatalf("got %q, %v", got, err)
		}
		_, _ = body.Discard(2)
	}
	stop()
	if rest, err := io.ReadAll(body); err != nil || len(rest) != 0 {
		t.Errorf("got %q, %v", rest, err)
	}
}
