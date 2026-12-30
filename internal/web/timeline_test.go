package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

func TestTimelineRoute(t *testing.T) {
	var asked time.Time
	history := func(_ context.Context, id string, since time.Time) (parser.Timeline, error) {
		asked = since
		switch id {
		case "shop":
			return parser.Timeline{Segments: []parser.Segment{}, Merged: 1}, nil
		case "broken":
			return parser.Timeline{}, errors.New("secret detail")
		case "refused":
			return parser.Timeline{}, &docker.StatusError{Code: 500, Message: "secret body"}
		}
		return parser.Timeline{}, factory.ErrUnknown
	}
	const body = `{"segments":[],"workingSeconds":0,"waitingSeconds":0,"merged":1,"sentBack":0,"running":false}` + "\n"
	day := time.Now().Add(-24 * time.Hour)
	tests := []struct {
		name, host, path string
		status           int
		body             string
		since            time.Time // zero when nothing is asked
	}{
		{"the last day", "localhost", "shop/timeline", 200, body, day},
		{"since a time", "localhost", "shop/timeline?since=2026-12-30T10:00:00Z", 200, body,
			time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)},
		{"not a time", "localhost", "shop/timeline?since=yesterday", 400, "since is not an RFC3339 time\n", time.Time{}},
		{"unknown factory", "localhost", "db/timeline", 404, "no such factory\n", day},
		{"cannot look", "localhost", "broken/timeline", 502, "cannot read the logs\n", day},
		{"daemon refuses", "localhost", "refused/timeline", 502, "cannot read the logs: status 500\n", day},
		{"rebound name", "evil.example", "shop/timeline", 403, "host is not local\n", time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked = time.Time{}
			req := httptest.NewRequest(http.MethodGet, "/api/factories/"+tt.path, nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			Handler(context.Background(), nil, nil, nil, history).ServeHTTP(rec, req)
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tt.status, tt.body)
			}
			if asked.Sub(tt.since).Abs() > time.Minute {
				t.Errorf("asked since %v, want %v", asked, tt.since)
			}
		})
	}
}

// One timeline can take many Docker reads, which stop when the reader leaves.
func TestTimelineEndsWithRequest(t *testing.T) {
	var got error
	history := func(ctx context.Context, _ string, _ time.Time) (parser.Timeline, error) {
		got = ctx.Err()
		return parser.Timeline{}, nil
	}
	gone, leave := context.WithCancel(context.Background())
	leave()
	req := httptest.NewRequestWithContext(gone, http.MethodGet, "/api/factories/shop/timeline", nil)
	req.Host = "localhost"
	Handler(context.Background(), nil, nil, nil, history).ServeHTTP(httptest.NewRecorder(), req)
	if !errors.Is(got, context.Canceled) {
		t.Errorf("history saw %v, want %v", got, context.Canceled)
	}
}
