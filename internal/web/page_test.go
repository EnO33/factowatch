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
	Handler(context.Background(), nil, func(context.Context) ([]factory.Factory, error) { return nil, nil }, nil, nil).ServeHTTP(rec, req)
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
	if rule := "#summary, .state { font-size: var(--count); }"; !strings.Contains(style, rule) {
		t.Errorf("style.css does not hold %q", rule)
	}
	// A second size further down would win over the shared one.
	if found := regexp.MustCompile(`(#summary|\.state) \{[^}]*font(-size)?:`).FindAllString(style, -1); len(found) != 1 {
		t.Errorf("sizes set for the summary or the state: %q", found)
	}
}

// No script runs here, so this reads the source: a link either starts with a
// constant that ends the GitHub host or is only a fragment of this page, whatever
// a log or the answer holds.
func TestScriptLinksOnlyToGitHubAndToThePage(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	for _, href := range []string{
		"link.href = `https://github.com/${repo}/issues/${part.slice(1)}`;",
		"open.href = `#factory=${encodeURIComponent(factory.container)}`;",
	} {
		if !strings.Contains(script, href) {
			t.Errorf("app.js does not hold %q", href)
		}
	}
	// Any other way to make or to follow a link. The fragment is read, and the
	// address is only rewritten without it.
	other := regexp.MustCompile(`\.href\b|'href'|element\('a'|createElement\('a'\)|\blocation\.\w+|\blocation *=|window\.open`)
	want := []string{
		"createElement('a')", ".href", // to GitHub
		"createElement('a')", ".href", // to the panel
		"'href'", "'href'", // the favicon
		"'href'", // the focused link, found again after a refresh
		"location.hash", "location.pathname", "location.search",
		"location.hash", // a clicked notification opens the panel
	}
	if found := other.FindAllString(script, -1); !slices.Equal(slices.Sorted(slices.Values(found)), slices.Sorted(slices.Values(want))) {
		t.Errorf("app.js makes links with %q", found)
	}
}

// No script runs here, so this reads the sources: the panel is a modal dialog,
// which Escape and its button close, and the fragment says which factory it shows.
func TestPageHasADetailPanel(t *testing.T) {
	tests := []struct{ path, holds string }{
		{"/", `<dialog id="panel">`},
		{"/", `<form method="dialog"><button>Close</button></form>`},
		{"/app.js", "panel.showModal()"},
		{"/app.js", "new URLSearchParams(location.hash.slice(1)).get('factory')"},
		{"/app.js", "addEventListener('hashchange', showPanel)"},
		{"/app.js", "panel.addEventListener('close'"},
		{"/app.js", "history.replaceState(null, '', location.pathname + location.search)"},
		// The whole card is the target of its link, and shows its focus.
		{"/style.css", "h2 a::after"},
		{"/style.css", "article:has(h2 a:focus-visible)"},
		// The panel takes the whole width of a phone.
		{"/style.css", "width: min(40rem, 100%);"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the sources: the page starts compact, the
// Large box brings the sizes of a wall screen back and the browser remembers it.
func TestPageHasTwoSizes(t *testing.T) {
	tests := []struct{ path, holds string }{
		{"/", `<label><input type="checkbox" id="large"> Large</label>`},
		{"/app.js", "large.checked = remembered('large');"},
		{"/app.js", "remember('large', large.checked);"},
		{"/app.js", "document.documentElement.classList.toggle('large', large.checked)"},
		{"/style.css", ":root.large {"},
		{"/style.css", "--count: 1.1rem;"},
		{"/style.css", "--count: 2rem;"},
		{"/style.css", "--scale: clamp(100%, 1.1vw, 150%);"},
		{"/style.css", "html { font-size: var(--scale); }"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the sources: an idle factory runs nothing,
// so its last step is marked and not highlighted, and a step the pipeline
// already names is not written again under it.
func TestPipelineOfAnIdleFactory(t *testing.T) {
	tests := []struct{ path, holds string }{
		{"/app.js", "pipeline(factory.pipeline, factory.stage, factory.state === 'idle')"},
		{"/app.js", "item.className = 'last';"},
		{"/app.js", "element('span', 'unseen', ', last step')"},
		{"/app.js", "if (factory.step !== factory.stage) addLinked('step', factory.step);"},
		{"/style.css", ".pipeline .last {"},
		{"/style.css", ".unseen {"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the sources: the panel follows the log of
// its factory, closes the stream with it, filters and highlights the lines,
// keeps 2000 of them and stops scrolling when the reader scrolls up.
func TestPanelShowsTheLog(t *testing.T) {
	tests := []struct{ path, holds string }{
		{"/", `<ol id="log" tabindex="0" aria-label="Log lines"></ol>`},
		{"/", `<button type="button" id="resume" hidden>Resume auto scroll</button>`},
		{"/", `id="filter-steps"`},
		{"/", `id="filter-problems"`},
		{"/app.js", "new EventSource(`api/factories/${encodeURIComponent(id)}/logs`)"},
		// Closing the panel closes the stream, and so does another factory.
		{"/app.js", "if (panel.open) return;"},
		{"/app.js", "stream?.source.close();"},
		// A log that is over is not asked for again.
		{"/app.js", "for (const [event, news] of [['end',"},
		{"/app.js", "['broken',"},
		{"/app.js", "const kept = 2000;"},
		{"/app.js", "while (log.childElementCount > kept) log.firstElementChild.remove();"},
		{"/app.js", "look(); // a scroll of the reader"},
		{"/style.css", "#logs:has(#filter-steps:checked) li:not([data-level])"},
		{"/style.css", "#logs:has(#filter-problems:checked) li:not([data-level=error], [data-level=warning])"},
		{"/style.css", `content: "error: ";`},
		{"/style.css", `content: "warning: ";`},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the source: whether the reader follows the
// log is remembered, a resize does not change it and the list goes back to its
// end after one.
func TestLogFollowsThroughAResize(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	for _, part := range []string{
		// A scroll event of a new size comes before the observer: it is not the reader.
		"if (size() === sized) following = atBottom();",
		"new ResizeObserver(settle).observe(log);",
		"if (following) toBottom();",
		"resume.hidden = following;",
	} {
		if !strings.Contains(script, part) {
			t.Errorf("app.js does not hold %q", part)
		}
	}
}

// No script runs here, so this reads the sources: on a desktop the open panel
// is not modal and the page leaves it its width, so it hides no card and the
// grid reflows. Narrower, it is modal and covers the page.
func TestPanelHidesNoCard(t *testing.T) {
	tests := []struct{ path, holds string }{
		{"/app.js", "const wide = matchMedia('(min-width: 60rem)');"},
		{"/app.js", "if (wide.matches) panel.show();"},
		{"/app.js", "else panel.showModal();"},
		// A window that crosses the width with the panel open changes its kind.
		{"/app.js", "wide.addEventListener('change'"},
		// Only a modal dialog closes on Escape by itself.
		{"/app.js", "if (event.key === 'Escape' && !panel.matches(':modal') && !ask.open) panel.close();"},
		// The close event of a panel already opened again changes nothing.
		{"/app.js", "if (panel.open) return;"},
		{"/style.css", "--panel: min(40rem, 45vw);"},
		{"/style.css", "dialog:not(:modal) {"},
		{"/style.css", "width: var(--panel);"},
		{"/style.css", "body:has(dialog[open]:not(:modal)) { padding-right: calc(var(--panel) + var(--gap)); }"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the sources: under the header of the card,
// the panel shows the timeline of its factory as a bar, a list and totals.
func TestPanelShowsTheTimeline(t *testing.T) {
	page := get(t, "localhost", "/").Body.String()
	header := strings.Index(page, `id="panel-body"`)
	timeline := strings.Index(page, `<section id="timeline"`)
	if header < 0 || timeline < header || strings.Index(page, `<section id="logs"`) < timeline {
		t.Error("the timeline is not between the header of the card and the log")
	}
	tests := []struct{ path, holds string }{
		// The bar repeats the list, which says everything in words.
		{"/", `<div id="bar" aria-hidden="true"></div>`},
		{"/", `<ol id="segments" tabindex="0" aria-label="Segments, newest first"></ol>`},
		{"/", `<dl id="totals"></dl>`},
		{"/app.js", "fetch(`api/factories/${encodeURIComponent(id)}/timeline`"},
		{"/app.js", "did.workingSeconds"},
		{"/app.js", "did.waitingSeconds"},
		{"/app.js", "did.merged"},
		{"/app.js", "did.sentBack"},
		// A segment whose end the log does not say is given no time.
		{"/app.js", "const end = segment.end ? Date.parse(segment.end) : last && did.running ? now : null;"},
		// The state does not tell: a paused factory may be in a running container.
		{"/app.js", "draw(did, factory.repo);"},
		// The answer for a factory the panel has left is dropped.
		{"/app.js", "if (timeline.dataset.factory !== id) return;"},
		// A refresh keeps the reader where they were in the list.
		{"/app.js", "past.scrollTop = same.offsetTop - offset;"},
		{"/style.css", "#segments {"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
}

// No script runs here, so this reads the sources: a button, and nothing else,
// asks for the permission, and a factory is told of once, when it enters a state
// that needs the human.
func TestPageNotifies(t *testing.T) {
	script := get(t, "localhost", "/app.js").Body.String()
	tests := []struct{ path, holds string }{
		{"/", `<button type="button" id="notify" hidden></button>`},
		{"/app.js", "const alerting = ['waiting', 'failed', 'stuck'];"},
		// The first answer is only remembered.
		{"/app.js", "let seen = null;"},
		{"/app.js", "const first = seen === null;"},
		// A refresh in the same state is no news.
		{"/app.js", "const entered = alerting.includes(state) && seen.get(container) !== state;"},
		{"/app.js", "if (entered && !first && notifying()) tell(factory);"},
		// A factory gone for a moment, or unread, keeps the state it had.
		{"/app.js", "if (state !== 'unknown') seen.set(container, state);"},
		{"/app.js", "announce(factories);"},
		{"/app.js", "window.focus();"},
		{"/app.js", "location.hash = new URLSearchParams({ factory: factory.container });"},
		// The choice survives a reload, and a browser that refuses storage.
		{"/app.js", "remembered('notify')"},
		{"/app.js", "remember('notify', wanted);"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
	// Asked once in the source, inside the click of the button.
	asked := regexp.MustCompile(`(?s)notify\.addEventListener\('click'.*?Notification\.requestPermission\(\).*?\n}\);`)
	if strings.Count(script, "requestPermission") != 1 || !asked.MatchString(script) {
		t.Error("the permission is not asked by the button only")
	}
}

// No script runs here, so this reads the sources: the panel shows the buttons
// the answer allows, asks before each action, sends it with the token of the
// page and lists the recent ones.
func TestPanelRunsActions(t *testing.T) {
	page := get(t, "localhost", "/").Body.String()
	for _, action := range actions {
		if button := `<button type="button" data-action="` + string(action) + `" hidden>`; !strings.Contains(page, button) {
			t.Errorf("the page does not hold %q", button)
		}
	}
	// Enter in the confirmation must cancel: its first button is the default one.
	ask := regexp.MustCompile(`(?s)<dialog id="ask".*?</dialog>`).FindString(page)
	if cancel := strings.Index(ask, `<button value="cancel" autofocus>`); cancel < 0 || strings.Index(ask, `value="go"`) < cancel {
		t.Errorf("Cancel is not the default button: %q", ask)
	}
	tests := []struct{ path, holds string }{
		{"/", `<section id="actions" aria-labelledby="actions-title" hidden>`},
		{"/", `<ol id="audit"`},
		// No token, no action: factowatch runs without --allow-actions.
		{"/app.js", `document.querySelector('meta[name="factowatch-token"]')?.content`},
		{"/app.js", "actions.hidden = !token || !factory;"},
		{"/app.js", "button.hidden = !factory.actions?.includes(button.dataset.action);"},
		// Only the answer of the confirmation runs an action.
		{"/app.js", "ask.returnValue = '';"},
		{"/app.js", "if (ask.returnValue === 'go') run(asked);"},
		{"/app.js", "const busy = ['working', 'checking', 'stuck'];"},
		{"/app.js", "the agent is interrupted and may leave uncommitted files"},
		{"/app.js", "method: 'POST',"},
		{"/app.js", "'Content-Type': 'application/json', 'X-FactoWatch-Token': token"},
		{"/app.js", "fetch('api/audit'"},
		// Escape in the confirmation does not close the panel behind it.
		{"/app.js", "if (event.key === 'Escape' && !panel.matches(':modal') && !ask.open) panel.close();"},
		{"/style.css", ".danger {"},
	}
	for _, tt := range tests {
		if !strings.Contains(get(t, "localhost", tt.path).Body.String(), tt.holds) {
			t.Errorf("%s does not hold %q", tt.path, tt.holds)
		}
	}
	if count := strings.Count(get(t, "localhost", "/app.js").Body.String(), "run(asked)"); count != 1 {
		t.Errorf("an action is run from %d places", count)
	}
}
