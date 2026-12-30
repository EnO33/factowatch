package web

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
)

// audited captures what is logged.
func audited(t *testing.T) *bytes.Buffer {
	t.Helper()
	var lines bytes.Buffer
	log.SetOutput(&lines)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &lines
}

// post sends the request of the page to run an action.
func post(handler http.Handler, token, path string) (int, string) {
	return postBody(handler, token, path, "{}")
}

func postBody(handler http.Handler, token, path, body string) (int, string) {
	rec := send(handler, http.MethodPost, path, body, map[string]string{
		"Content-Type": "application/json", "Origin": "http://localhost:8090", "X-FactoWatch-Token": token,
	})
	return rec.Code, rec.Body.String()
}

func TestActionRoute(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		body   string
		result string
	}{
		{"done", nil, 204, "", `result="done"`},
		{"unknown", factory.ErrUnknown, 404, "no such factory\n", `result="no such factory"`},
		{"state", factory.ErrState, 409, factory.ErrState.Error() + "\n", factory.ErrState.Error()},
		{"refused", &docker.StatusError{Code: 500, Message: "secret path"}, 502, "Docker refused the action: status 500\n", "secret path"},
		{"unreachable", errors.New("dial /secret.sock"), 502, "cannot reach Docker\n", "dial /secret.sock"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := audited(t)
			var got string
			handler, token := actingAs(t, func(ctx context.Context, id string, action factory.Action, _ factory.Confirmed) (string, error) {
				if _, limited := ctx.Deadline(); !limited {
					t.Error("the action has no time limit")
				}
				got = string(action) + " " + id
				return "Alpha", tt.err
			})
			code, body := post(handler, token, "/api/factories/alpha/actions/stop")
			if code != tt.status || body != tt.body || got != "stop alpha" {
				t.Errorf("got %d %q for %q", code, body, got)
			}
			line := lines.String()
			for _, part := range []string{`action="stop"`, `factory="Alpha"`, `target="alpha"`, tt.result} {
				if !strings.Contains(line, part) {
					t.Errorf("audit line %q lacks %q", line, part)
				}
			}
			if strings.Count(line, "\n") != 1 || strings.Contains(line, token) {
				t.Errorf("audit: %q", line)
			}
		})
	}
}

func TestOneActionAtATime(t *testing.T) {
	lines := audited(t)
	started, release := make(chan string), make(chan struct{})
	handler, token := actingAs(t, func(_ context.Context, id string, action factory.Action, _ factory.Confirmed) (string, error) {
		// Only restarts wait: a stop that is not refused answers, and fails the test.
		if action == factory.Restart {
			started <- id
			<-release
		}
		return id, nil
	})
	done := make(chan int)
	send := func(id string) {
		code, _ := post(handler, token, "/api/factories/"+id+"/actions/restart")
		done <- code
	}
	go send("alpha")
	<-started
	if code, body := post(handler, token, "/api/factories/alpha/actions/stop"); code != 409 || body != "an action is already running on this factory\n" {
		t.Errorf("same factory: %d %q", code, body)
	}
	const refused = `action="stop" factory="" target="alpha" result="an action is already running on this factory"`
	if got := lines.String(); !strings.Contains(got, refused) || strings.Count(got, "\n") != 1 {
		t.Errorf("audit of the refused action: %q", got)
	}
	go send("beta")
	<-started
	close(release)
	for range 2 {
		if code := <-done; code != http.StatusNoContent {
			t.Errorf("got %d", code)
		}
	}
	go send("alpha")
	<-started
	if code := <-done; code != http.StatusNoContent {
		t.Errorf("afterwards: got %d", code)
	}
}

// A page that goes away does not cancel its action, and the answer has as long
// as the action.
func TestActionOutlivesThePage(t *testing.T) {
	audited(t)
	handler, token := actingAs(t, func(ctx context.Context, _ string, _ factory.Action, _ factory.Confirmed) (string, error) {
		return "alpha", ctx.Err()
	})
	gone, leave := context.WithCancel(context.Background())
	leave()
	req := httptest.NewRequestWithContext(gone, http.MethodPost, "http://localhost/api/factories/alpha/actions/stop", nil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost")
	req.Header.Set("X-FactoWatch-Token", token)
	rec := &deadlines{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
	if time.Until(rec.deadline) < actionTimeout {
		t.Errorf("write deadline: %v", rec.deadline)
	}
}

// The shutdown gives an action under way a moment, then cancels it, so that its
// line is logged before factowatch stops.
func TestShutdownEndsAnAction(t *testing.T) {
	lines := audited(t)
	synctest.Test(t, func(t *testing.T) {
		shutdown, stop := context.WithCancel(context.Background())
		defer stop()
		handler := Handler(shutdown, &Actions{Do: func(ctx context.Context, _ string, _ factory.Action, _ factory.Confirmed) (string, error) {
			<-ctx.Done()
			return "Alpha", ctx.Err()
		}}, nil, nil, nil)
		token := tokenTag.FindStringSubmatch(call(handler, http.MethodGet, "/", nil).Body.String())[1]
		began := time.Now()
		time.AfterFunc(time.Second, stop)
		post(handler, token, "/api/factories/alpha/actions/stop")
		if took := time.Since(began); took != time.Second+actionGrace {
			t.Errorf("the action ended after %v", took)
		}
	})
	if got := lines.String(); !strings.Contains(got, `factory="Alpha" target="alpha" result="context canceled"`) {
		t.Errorf("audit: %q", got)
	}
}
