package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
)

const actionRoute = "/api/factories/alpha/actions/pause"

var tokenTag = regexp.MustCompile(`<meta name="factowatch-token" content="([^"]*)">`)

// call sends one request to handler, for localhost unless header names a Host.
func call(handler http.Handler, method, path string, header map[string]string) *httptest.ResponseRecorder {
	return send(handler, method, path, "{}", header)
}

// send is call with a body of its own.
func send(handler http.Handler, method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "localhost:8090"
	for name, value := range header {
		if name == "Host" {
			req.Host = value
		} else {
			req.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// acting is a handler with actions allowed, and the token its page holds.
func acting(t *testing.T) (http.Handler, string) {
	t.Helper()
	return actingAs(t, func(context.Context, string, factory.Action, factory.Confirmed) (string, error) { return "alpha", nil })
}

// actingAs is the same, the actions being run by act.
func actingAs(t *testing.T, act Actor) (http.Handler, string) {
	t.Helper()
	handler := Handler(context.Background(), &Actions{Do: act}, nil, nil, nil)
	found := tokenTag.FindStringSubmatch(call(handler, http.MethodGet, "/", nil).Body.String())
	if found == nil || len(found[1]) < 26 {
		t.Fatalf("no token in the page: %q", found)
	}
	return handler, found[1]
}

func TestWriteProtection(t *testing.T) {
	handler, token := acting(t)
	_, other := acting(t)
	if token == other {
		t.Fatal("two starts share a token")
	}
	// Each case changes one thing of a request that passes.
	tests := []struct {
		name, method, header, value string
		status                      int
		body                        string
	}{
		{name: "complete", status: http.StatusNoContent},
		{name: "charset", header: "Content-Type", value: "application/json; charset=utf-8", status: http.StatusNoContent},
		{name: "GET", method: http.MethodGet, status: 403, body: "method is not POST\n"},
		{name: "HEAD", method: http.MethodHead, status: 403, body: "method is not POST\n"},
		{name: "PUT", method: http.MethodPut, status: 403, body: "method is not POST\n"},
		{name: "preflight", method: http.MethodOptions, status: 403, body: "method is not POST\n"},
		{name: "no content type", header: "Content-Type", status: 403, body: "content type is not JSON\n"},
		{name: "form", header: "Content-Type", value: "text/plain", status: 403, body: "content type is not JSON\n"},
		{name: "foreign host", header: "Host", value: "evil.example", status: 403, body: "host is not local\n"},
		{name: "no origin", header: "Origin", status: 403, body: "origin is not the page\n"},
		{name: "null origin", header: "Origin", value: "null", status: 403, body: "origin is not the page\n"},
		{name: "other site", header: "Origin", value: "https://evil.example", status: 403, body: "origin is not the page\n"},
		{name: "other port", header: "Origin", value: "http://localhost:3000", status: 403, body: "origin is not the page\n"},
		{name: "other scheme", header: "Origin", value: "https://localhost:8090", status: 403, body: "origin is not the page\n"},
		{name: "no token", header: "X-FactoWatch-Token", status: 403, body: "token is wrong\n"},
		{name: "old token", header: "X-FactoWatch-Token", value: other, status: 403, body: "token is wrong\n"},
		{name: "cut token", header: "X-FactoWatch-Token", value: token[1:], status: 403, body: "token is wrong\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := map[string]string{
				"Content-Type":       "application/json",
				"Origin":             "http://localhost:8090",
				"X-FactoWatch-Token": token,
			}
			if tt.header != "" {
				header[tt.header] = tt.value
			}
			method := tt.method
			if method == "" {
				method = http.MethodPost
			}
			rec := call(handler, method, actionRoute, header)
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q, want %d %q", rec.Code, rec.Body, tt.status, tt.body)
			}
			for name, want := range map[string]string{
				"Content-Security-Policy": "default-src 'self'; base-uri 'none'; frame-ancestors 'none'",
				"X-Content-Type-Options":  "nosniff",
			} {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s: got %q, want %q", name, got, want)
				}
			}
			for name := range rec.Header() {
				if strings.HasPrefix(name, "Access-Control-") {
					t.Errorf("answers with %s", name)
				}
			}
		})
	}
}

func TestWithoutActions(t *testing.T) {
	handler := Handler(context.Background(), nil, nil, nil, nil)
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodOptions} {
		header := map[string]string{"Content-Type": "application/json", "Origin": "http://localhost:8090"}
		if code := call(handler, method, actionRoute, header).Code; code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", method, code)
		}
	}
	if code := call(handler, http.MethodGet, "/api/audit", nil).Code; code != http.StatusNotFound {
		t.Errorf("audit: got %d, want 404", code)
	}
	if page := call(handler, http.MethodGet, "/", nil).Body.String(); strings.Contains(page, "factowatch-token") {
		t.Error("the page holds a token")
	}
}

// A page kept by the browser would hold the token of an earlier start.
func TestPageWithATokenIsNotStored(t *testing.T) {
	handler, _ := acting(t)
	if got := call(handler, http.MethodGet, "/", nil).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
}

func TestWriteBodyIsLimited(t *testing.T) {
	var read error
	guarded := guard("t", func(_ http.ResponseWriter, r *http.Request) { _, read = io.ReadAll(r.Body) })
	req := httptest.NewRequest(http.MethodPost, "http://localhost/", strings.NewReader(strings.Repeat("a", maxBody+1)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://localhost")
	req.Header.Set("X-FactoWatch-Token", "t")
	guarded(httptest.NewRecorder(), req)
	if read == nil {
		t.Error("a body over the limit is read whole")
	}
}

// The middleware is on every write route, whatever the action.
func TestEveryActionIsGuarded(t *testing.T) {
	handler, _ := actingAs(t, func(context.Context, string, factory.Action, factory.Confirmed) (string, error) {
		t.Error("an action ran without the token")
		return "", nil
	})
	for _, action := range slices.Concat(actions, forgeActions) {
		rec := call(handler, http.MethodPost, "/api/factories/alpha/actions/"+string(action), map[string]string{
			"Content-Type": "application/json", "Origin": "http://localhost:8090",
		})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", action, rec.Code)
		}
	}
}

// The policy is on the page itself, and it allows no frame.
func TestPageSecurityPolicy(t *testing.T) {
	handler, _ := acting(t)
	got := call(handler, http.MethodGet, "/", nil).Header().Get("Content-Security-Policy")
	for _, rule := range []string{"default-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(got, rule) {
			t.Errorf("policy %q lacks %q", got, rule)
		}
	}
}
