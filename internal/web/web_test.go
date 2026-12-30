package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EnO33/factowatch/internal/docker"
	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

func TestHandler(t *testing.T) {
	one := func(context.Context) ([]factory.Factory, error) {
		return []factory.Factory{{Name: "shop", Container: "c",
			Status: parser.Status{State: parser.Idle}}}, nil
	}
	broken := func(context.Context) ([]factory.Factory, error) { return nil, errors.New("dial /secret.sock") }
	refusing := func(context.Context) ([]factory.Factory, error) {
		return nil, &docker.StatusError{Code: 500, Message: "secret body"}
	}
	unencodable := func(context.Context) ([]factory.Factory, error) {
		return []factory.Factory{{Status: parser.Status{Since: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}}}, nil
	}
	const (
		get      = http.MethodGet
		local    = "127.0.0.1:8080"
		refused  = "Method Not Allowed\n"
		notLocal = "host is not local\n"
		body     = `[{"name":"shop","container":"c","state":"idle"}]` + "\n"
	)
	tests := []struct {
		name, method, host, path string
		list                     Lister
		status                   int
		body                     string
	}{
		{"health", get, local, "/healthz", one, http.StatusOK, "ok\n"},
		{"health is read only", http.MethodPost, local, "/healthz", one, http.StatusMethodNotAllowed, refused},
		{"unknown path", get, local, "/nope", one, http.StatusNotFound, "404 page not found\n"},
		{"factories", get, local, "/api/factories", one, http.StatusOK, body},
		{"factories are read only", http.MethodPost, local, "/api/factories", one, http.StatusMethodNotAllowed, refused},
		{"no daemon", get, local, "/api/factories", broken, http.StatusBadGateway, "cannot list the factories\n"},
		{"daemon refuses", get, local, "/api/factories", refusing, http.StatusBadGateway, "cannot list the factories: status 500\n"},
		{"unencodable answer", get, local, "/api/factories", unencodable, http.StatusInternalServerError,
			"encode factories: json: error calling MarshalJSON for type *time.Time: " +
				"year outside of range [0,9999]\n"},
		{"localhost", get, "localhost:9000", "/api/factories", one, http.StatusOK, body},
		{"localhost without port", get, "LocalHost", "/api/factories", one, http.StatusOK, body},
		{"IPv6 loopback", get, "[::1]:8080", "/api/factories", one, http.StatusOK, body},
		{"IPv6 loopback without port", get, "[::1]", "/api/factories", one, http.StatusOK, body},
		{"rebound name", get, "evil.example:8080", "/api/factories", one, http.StatusForbidden, notLocal},
		{"name ending in localhost", get, "evil.localhost.example", "/api/factories", one, http.StatusForbidden, notLocal},
		{"other address", get, "192.168.1.2:8080", "/api/factories", one, http.StatusForbidden, notLocal},
		{"no host", get, "", "/healthz", one, http.StatusForbidden, notLocal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			Handler(context.Background(), nil, tt.list, nil, nil).ServeHTTP(rec, req)
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tt.status, tt.body)
			}
			kind := rec.Header().Get("Content-Type")
			if isJSON := strings.HasPrefix(tt.body, "["); isJSON != (kind == "application/json") {
				t.Errorf("content type %q", kind)
			}
		})
	}
}

// Without a CORS header a page of another site, which can send a request with a
// local Host, cannot read the answer.
func TestNoCORSHeader(t *testing.T) {
	list := func(context.Context) ([]factory.Factory, error) { return nil, nil }
	history := func(_ context.Context, id string, _ time.Time) (parser.Timeline, error) {
		if id != "shop" {
			return parser.Timeline{}, factory.ErrUnknown
		}
		return parser.Timeline{}, nil
	}
	handler := Handler(context.Background(), nil, list, tailing(saying(nil, parser.Line{Text: "a"})), history)
	for _, path := range []string{"/", "/app.js", "/healthz", "/api/factories",
		"/api/factories/shop/logs", "/api/factories/db/logs",
		"/api/factories/shop/timeline", "/api/factories/db/timeline"} {
		for _, method := range []string{http.MethodGet, http.MethodOptions} {
			req := httptest.NewRequest(method, path, nil)
			req.Host = "localhost"
			req.Header.Set("Origin", "https://evil.example")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			for name := range rec.Header() {
				if strings.HasPrefix(name, "Access-Control-") {
					t.Errorf("%s %s answers with %s", method, path, name)
				}
			}
		}
	}
}
