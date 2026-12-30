package web

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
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

// The tab shows one of these. They are files: the security policy refuses a
// data: picture.
func TestFavicons(t *testing.T) {
	for _, name := range []string{"/ok.svg", "/alert.svg", "/unknown.svg"} {
		rec := get(t, "localhost", name)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
			t.Errorf("%s: got %d %q", name, rec.Code, rec.Header().Get("Content-Type"))
		}
		if err := xml.Unmarshal(rec.Body.Bytes(), new(struct{})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if page := get(t, "localhost", "/").Body.String(); !strings.Contains(page, `href="ok.svg"`) {
		t.Error("the page does not start with an icon")
	}
}

// No script runs here, so this reads the source: the states are counted in the
// order of the spec, and the title and the icon follow the stuck and failed
// factories.
func TestPageSummarisesTheStates(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	order := []parser.State{factory.Stuck, parser.Failed, parser.Waiting, factory.Down,
		parser.Paused, parser.Working, parser.Checking, parser.Idle, parser.Unknown}
	quoted := make([]string, len(order))
	for i, state := range order {
		quoted[i] = "'" + string(state) + "'"
	}
	for _, part := range []string{
		"const states = [" + strings.Join(quoted, ", ") + "];",
		"const present = states.filter(count);",
		"const alerts = present.filter((state) => state === 'stuck' || state === 'failed');",
		"alerts.length ? 'alert.svg' : 'ok.svg'",
		"summarise(factories);",
		"tab('no answer', 'unknown.svg');",
		"document.title",
	} {
		if !strings.Contains(script, part) {
			t.Errorf("app.js does not hold %q", part)
		}
	}
	if page := get(t, "localhost", "/").Body.String(); !strings.Contains(page, `id="summary"`) {
		t.Error("the page has no summary")
	}
}

// Read from two metres, on a phone too: what the summary counts is as large as
// the state of a card, on every screen.
func TestSummaryIsAsLargeAsTheCardState(t *testing.T) {
	style := get(t, "localhost", "/style.css").Body.String()
	if rule := "#summary, .state { font-size: 2rem; }"; !strings.Contains(style, rule) {
		t.Errorf("style.css does not hold %q", rule)
	}
	// A second size further down would win over the shared one.
	if found := regexp.MustCompile(`(#summary|\.state) \{[^}]*font(-size)?:`).FindAllString(style, -1); len(found) != 1 {
		t.Errorf("sizes set for the summary or the state: %q", found)
	}
}

// No script runs here, so this reads the source: the only link the script makes
// starts with a constant that ends the host, whatever a log or the answer holds.
func TestScriptLinksOnlyToGitHub(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	href := "link.href = `https://github.com/${repo}/issues/${part.slice(1)}`;"
	if !strings.Contains(script, href) {
		t.Errorf("app.js does not hold %q", href)
	}
	// Any other way to make or to follow a link.
	other := regexp.MustCompile(`\.href\b|'href'|element\('a'|createElement\('a'\)|\blocation\b|window\.open`)
	want := []string{"createElement('a')", ".href", "'href'", "'href'"} // the link, then the favicon
	if found := other.FindAllString(script, -1); !slices.Equal(slices.Sorted(slices.Values(found)), slices.Sorted(slices.Values(want))) {
		t.Errorf("app.js makes links with %q", found)
	}
}
