package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	handler, token := actingAs(t, func(_ context.Context, id string, action factory.Action) (string, error) {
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
