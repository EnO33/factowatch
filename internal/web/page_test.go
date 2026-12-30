package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
)

func get(t *testing.T, host, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	Handler(func(context.Context) ([]factory.Factory, error) { return nil, nil }).ServeHTTP(rec, req)
	return rec
}

func TestPage(t *testing.T) {
	tests := []struct{ path, kind, holds string }{
		{"/", "text/html; charset=utf-8", `<script src="app.js" defer></script>`},
		{"/app.js", "text/javascript; charset=utf-8", "textContent"},
		{"/style.css", "text/css; charset=utf-8", "prefers-color-scheme: dark"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := get(t, "localhost", tt.path)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tt.holds) {
				t.Errorf("got %d without %q", rec.Code, tt.holds)
			}
			for header, want := range map[string]string{
				"Content-Type":            tt.kind,
				"Content-Security-Policy": "default-src 'self'; base-uri 'none'; frame-ancestors 'none'",
				"X-Content-Type-Options":  "nosniff",
			} {
				if got := rec.Header().Get(header); got != want {
					t.Errorf("%s: got %q, want %q", header, got, want)
				}
			}
			if code := get(t, "evil.example", tt.path).Code; code != http.StatusForbidden {
				t.Errorf("rebound name got %d", code)
			}
		})
	}
}

// Log text reaches the page as data. These are the ways a script could turn
// data into markup or code.
func TestScriptNeverParsesText(t *testing.T) {
	sink := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|createContextualFragment|DOMParser|setHTML|srcdoc|\beval\b|\bFunction\(`)
	if found := sink.FindString(get(t, "localhost", "/app.js").Body.String()); found != "" {
		t.Errorf("app.js uses %s", found)
	}
}

// No script runs here, so this reads the source: the age is computed from
// lastErrorAt and written on the error line.
func TestScriptShowsTheAgeOfTheError(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	for _, part := range []string{"minutes(factory.lastErrorAt)", "`last error${age}: "} {
		if !strings.Contains(script, part) {
			t.Errorf("app.js does not hold %q", part)
		}
	}
}

// No script runs here, so this reads the source: the steps come from the answer
// and the current one is marked for the eye and for a screen reader.
func TestPageMarksTheCurrentStep(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	for _, part := range []string{"factory.pipeline", "factory.stage", "'aria-current', 'step'"} {
		if !strings.Contains(script, part) {
			t.Errorf("app.js does not hold %q", part)
		}
	}
	if style := get(t, "localhost", "/style.css").Body.String(); !strings.Contains(style, "[aria-current]") {
		t.Error("style.css does not highlight the current step")
	}
}
