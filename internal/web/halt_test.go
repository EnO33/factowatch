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

func TestHaltState(t *testing.T) {
	tests := []struct {
		name   string
		halted bool
		err    error
		status int
		body   string
	}{
		{"halted", true, nil, 200, `{"halted":true}` + "\n"},
		{"running", false, nil, 200, `{"halted":false}` + "\n"},
		{"unknown", false, factory.ErrUnknown, 404, "no such factory\n"},
		{"no repository", false, factory.ErrNoForge, 409, factory.ErrNoForge.Error() + "\n"},
		{"refused", false, fmt.Errorf("%w: %w", factory.ErrForge, &github.StatusError{Code: 401}), 502, "GitHub refused the request: status 401\n"},
		{"unreachable", false, fmt.Errorf("%w: %w", factory.ErrForge, errors.New("dial secret")), 502, "cannot reach GitHub\n"},
		{"label dropped", false, fmt.Errorf("%w: %w", factory.ErrForge, github.ErrNoLabel), 502, github.ErrNoLabel.Error() + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			audited(t)
			handler := Handler(context.Background(), &Actions{Halted: func(_ context.Context, id string) (bool, error) {
				if id != "alpha" {
					t.Errorf("asked about %q", id)
				}
				return tt.halted, tt.err
			}}, nil, nil, nil)
			rec := call(handler, http.MethodGet, "/api/factories/alpha/halt", nil)
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q", rec.Code, rec.Body)
			}
		})
	}
}

// The halt actions go through the same middleware and audit as the others.
func TestHaltActions(t *testing.T) {
	lines := audited(t)
	var got []factory.Action
	handler, token := actingAs(t, func(_ context.Context, id string, action factory.Action, _ factory.Confirmed) (string, error) {
		got = append(got, action)
		return id, nil
	})
	for _, action := range []string{"halt", "resume"} {
		path := "/api/factories/alpha/actions/" + action
		if rec := call(handler, http.MethodPost, path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s without protection headers: %d", action, rec.Code)
		}
		if code, body := post(handler, token, path); code != http.StatusNoContent {
			t.Errorf("%s: %d %q", action, code, body)
		}
	}
	if fmt.Sprint(got) != "[halt resume]" || lines.Len() == 0 {
		t.Errorf("ran %v, audit %q", got, lines)
	}
}

func TestNoHaltRouteWithoutActions(t *testing.T) {
	handler := Handler(context.Background(), nil, nil, nil, nil)
	if rec := call(handler, http.MethodGet, "/api/factories/alpha/halt", nil); rec.Code != http.StatusNotFound {
		t.Errorf("got %d", rec.Code)
	}
}

// The repository the owner confirmed reaches the action, and the audit names it.
func TestHaltSendsTheConfirmedRepository(t *testing.T) {
	tests := []struct {
		name, body, repo, target string
		err                      error
		status                   int
	}{
		{"confirmed", `{"repo":"owner/name"}`, "owner/name", "owner/name", nil, 204},
		{"moved", `{"repo":"owner/name"}`, "owner/name", "owner/name", factory.ErrMoved, 409},
		{"none", `{}`, "", "alpha", factory.ErrMoved, 409},
		{"not a repository", `{"repo":"../x"}`, "", "alpha", factory.ErrMoved, 409},
		{"not JSON", `repo`, "", "alpha", factory.ErrMoved, 409},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := audited(t)
			handler, token := actingAs(t, func(_ context.Context, _ string, _ factory.Action, asked factory.Confirmed) (string, error) {
				repo := asked.Repo
				if repo != tt.repo {
					t.Errorf("got repository %q", repo)
				}
				return "Alpha", tt.err
			})
			code, body := postBody(handler, token, "/api/factories/alpha/actions/halt", tt.body)
			if code != tt.status || (tt.err != nil && body != tt.err.Error()+"\n") {
				t.Errorf("got %d %q", code, body)
			}
			if got, _ := recent(t, handler); len(got) != 1 || got[0].Target != tt.target {
				t.Errorf("shown %+v", got)
			}
			if !strings.Contains(lines.String(), `target="`+tt.target+`"`) {
				t.Errorf("logged %q", lines)
			}
		})
	}
}

// Each read of the halt state costs a GitHub request: no other site may make one.
func TestHaltStateRefusesOtherSites(t *testing.T) {
	tests := []struct {
		site   string
		status int
	}{{"", 200}, {"same-origin", 200}, {"none", 200}, {"same-site", 403}, {"cross-site", 403}}
	for _, tt := range tests {
		asked := false
		handler := Handler(context.Background(), &Actions{Halted: func(context.Context, string) (bool, error) {
			asked = true
			return false, nil
		}}, nil, nil, nil)
		rec := call(handler, http.MethodGet, "/api/factories/alpha/halt", map[string]string{"Sec-Fetch-Site": tt.site})
		if rec.Code != tt.status || asked != (tt.status == 200) {
			t.Errorf("from %q: %d, GitHub asked %v", tt.site, rec.Code, asked)
		}
	}
}
