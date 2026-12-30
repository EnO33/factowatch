package web

import (
	"net/http"
	"strings"
	"testing"
)

// holds reports each part that text lacks.
func holds(t *testing.T, name, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%s does not hold %q", name, part)
		}
	}
}

// The factory pause is preferred over the container one, so it comes first. Its
// buttons start hidden: only a factory that can be halted shows one.
func TestPagePresentsTheFactoryPauseFirst(t *testing.T) {
	page := get(t, "localhost", "/").Body.String()
	factory, container := strings.Index(page, `data-action="halt" hidden>Pause factory<`), strings.Index(page, `data-action="pause"`)
	if factory < 0 || factory > container {
		t.Errorf("halt button at %d, container pause at %d", factory, container)
	}
	holds(t, "the page", page, `data-action="resume" hidden>Resume factory<`, `id="halt-state" role="status"`)
}

// No script runs here, so this reads the source: the state of the halt is asked
// for, and both the page and the confirmation say what a pause does.
func TestScriptPausesAndResumesTheFactory(t *testing.T) {
	rec := get(t, "localhost", "/app.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	holds(t, "app.js", rec.Body.String(),
		"factory.halt", "id, 'halt')", "halted ? 'resume' : 'halt'",
		"halt: `Opens a factory:halt issue in {repo}.", "resume: `Closes the open factory:halt issues of {repo}:",
		"finishes its current step, then stops taking work")
}

// The owner reads which repository the action writes to, and that one is sent.
func TestScriptNamesTheRepository(t *testing.T) {
	holds(t, "app.js", get(t, "localhost", "/app.js").Body.String(),
		"repo: factory.repo",
		"getElementById('ask-text').textContent = consequences[asked.action].replace('{repo}', asked.repo)",
		"body: JSON.stringify({ repo, pr, text })")
}

// The halt state is read at most every 30 s, a read overtaken by an action is
// dropped, and the focus of a factory button does not go to a container one.
func TestScriptGuardsTheHaltState(t *testing.T) {
	rec := get(t, "localhost", "/app.js")
	holds(t, "app.js", rec.Body.String(),
		"Date.now() - known?.at < 30000",
		"cache.get(key) !== entry",
		"(next ?? document.getElementById('halt-state')).focus(")
	holds(t, "the page", get(t, "localhost", "/").Body.String(), `id="halt-state" role="status" tabindex="-1"`)
}
