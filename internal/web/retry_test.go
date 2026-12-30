package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/github"
)

// The typed text reaches the action as it was, and is never logged nor kept.
func TestRetryRoute(t *testing.T) {
	refused := &github.StatusError{Code: 403}
	tests := []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"done", nil, 204, ""},
		{"empty", factory.ErrNoText, 400, factory.ErrNoText.Error() + "\n"},
		{"not blocked", factory.ErrNotBlocked, 409, factory.ErrNotBlocked.Error() + "\n"},
		{"half done", fmt.Errorf("%w: %w", factory.ErrPosted, refused), 502, factory.ErrPosted.Error() + ": status 403\n"},
		{"half done, unreachable", fmt.Errorf("%w: %w", factory.ErrPosted, errors.New("x")), 502, factory.ErrPosted.Error() + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := audited(t)
			var got factory.Confirmed
			handler, token := actingAs(t, func(_ context.Context, _ string, action factory.Action, asked factory.Confirmed) (string, error) {
				if action != factory.Retry {
					t.Errorf("action %q", action)
				}
				got = asked
				return "Alpha", tt.err
			})
			code, body := postBody(handler, token, "/api/factories/alpha/actions/retry",
				`{"repo":"owner/name","pr":7,"text":" private \u003cb\u003e\n"}`)
			want := factory.Confirmed{Repo: "owner/name", PR: 7, Text: " private <b>\n"}
			if code != tt.status || body != tt.body || got != want {
				t.Errorf("got %d %q for %+v", code, body, got)
			}
			entries, _ := recent(t, handler)
			if len(entries) != 1 || entries[0].Target != "owner/name#7" {
				t.Errorf("shown %+v", entries)
			}
			if strings.Contains(lines.String()+fmt.Sprint(entries), "private") {
				t.Errorf("the text is in the audit: %q %+v", lines, entries)
			}
		})
	}
}

func TestReviewRoute(t *testing.T) {
	audited(t)
	asked := 0
	handler := Handler(context.Background(), &Actions{Review: func(context.Context, string) (factory.Review, error) {
		asked++
		return factory.Review{Repo: "owner/name", PR: 7, Title: "T", Blocked: true,
			Comments: []factory.Comment{{Author: "bot", Body: "why"}}}, nil
	}}, nil, nil, nil)
	rec := call(handler, http.MethodGet, "/api/factories/alpha/retry", nil)
	want := `{"repo":"owner/name","pr":7,"title":"T","blocked":true,"comments":[{"author":"bot","body":"why"}]}` + "\n"
	if rec.Code != 200 || rec.Body.String() != want {
		t.Errorf("got %d %q", rec.Code, rec.Body)
	}
	rec = call(handler, http.MethodGet, "/api/factories/alpha/retry", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusForbidden || asked != 1 {
		t.Errorf("from another site: %d, asked %d times", rec.Code, asked)
	}
	without := Handler(context.Background(), nil, nil, nil, nil)
	if rec := call(without, http.MethodGet, "/api/factories/alpha/retry", nil); rec.Code != http.StatusNotFound {
		t.Errorf("without actions: %d", rec.Code)
	}
}
