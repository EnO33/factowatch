package web

import (
	"strings"
	"testing"
)

// The comments, the field and the button of a retry are in the panel. The field
// is empty: factowatch never writes or suggests the decision.
func TestPageHoldsTheRetryForm(t *testing.T) {
	page := get(t, "localhost", "/").Body.String()
	holds(t, "the page", page, `id="retry" aria-labelledby="retry-title" hidden`,
		`id="retry-state" role="status" tabindex="-1"`, `<ol id="comments" tabindex="0"`,
		`<label for="decision">Your decision</label>`,
		`<textarea id="decision" rows="4" autocomplete="off"></textarea>`,
		`data-action="retry" hidden>Retry<`)
	if strings.Contains(page, "placeholder=") {
		t.Error("the page suggests a text")
	}
}

// No script runs here, so this reads the source: the pull request is read, the
// confirmation says the consequence, and what was typed is what is sent.
func TestScriptRetries(t *testing.T) {
	holds(t, "app.js", get(t, "localhost", "/app.js").Body.String(),
		"id, 'retry')",
		"retry: 'Posts your text on pull request #{pr} of {repo}, then asks for one more review.'",
		"text: decision.value",
		"body: JSON.stringify({ repo, pr, text })",
		"decision.setCustomValidity(decision.value.trim() ? '' : 'Type your decision first.')")
}

// A refresh writes the field only when it turns to another pull request, and the
// text is kept for a reload of the tab.
func TestScriptKeepsTheTypedText(t *testing.T) {
	holds(t, "app.js", get(t, "localhost", "/app.js").Body.String(),
		"if (decision.dataset.key !== key) {",
		"remember(`draft ${key}`, value, 'sessionStorage')",
		"stored(`draft ${key}`, 'sessionStorage')",
		"decision.addEventListener('input'")
}
