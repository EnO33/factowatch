package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
)

// recent reads the audit lines the page shows.
func recent(t *testing.T, handler http.Handler) ([]entry, string) {
	t.Helper()
	rec := call(handler, http.MethodGet, "/api/audit", nil)
	var lines []entry
	if err := json.Unmarshal(rec.Body.Bytes(), &lines); err != nil {
		t.Fatalf("got %d %q: %v", rec.Code, rec.Body, err)
	}
	return lines, rec.Body.String()
}

// The page gets what it is told of a failure, not what is only logged.
func TestAuditRoute(t *testing.T) {
	audited(t)
	handler, token := actingAs(t, func(_ context.Context, id string, _ factory.Action, _ factory.Confirmed) (string, error) {
		if id == "broken" {
			return "Broken", errors.New("dial /secret.sock")
		}
		return "Alpha", nil
	})
	if _, body := recent(t, handler); body != "[]\n" {
		t.Errorf("before any action: %q", body)
	}
	post(handler, token, "/api/factories/alpha/actions/stop")
	post(handler, token, "/api/factories/broken/actions/start")
	lines, body := recent(t, handler)
	if strings.Contains(body, "secret") {
		t.Errorf("the page is told of the host: %q", body)
	}
	want := []entry{
		{Action: factory.Start, Factory: "Broken", Target: "broken", Result: "cannot reach Docker"},
		{Action: factory.Stop, Factory: "Alpha", Target: "alpha", Result: "done"},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %+v", lines)
	}
	for i, line := range lines {
		if line.At.IsZero() {
			t.Errorf("line %d has no time", i)
		}
		line.At = want[i].At
		if line != want[i] {
			t.Errorf("line %d: got %+v, want %+v", i, line, want[i])
		}
	}
}

func TestAuditKeepsTheLast20(t *testing.T) {
	audited(t)
	handler, token := acting(t)
	for i := range 25 {
		post(handler, token, fmt.Sprintf("/api/factories/f%d/actions/stop", i))
	}
	lines, _ := recent(t, handler)
	if len(lines) != 20 || lines[0].Target != "f24" || lines[19].Target != "f5" {
		t.Errorf("got %d lines: %+v", len(lines), lines)
	}
}
