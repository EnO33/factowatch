package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/EnO33/factowatch/internal/factory"
)

// A cause may hold text of the daemon, which must not start a log line of its own.
func TestCauseStaysOnOneLogLine(t *testing.T) {
	cause := errors.New("daemon: oops\nfactowatch: audit forged")
	list := func(context.Context) ([]factory.Factory, error) { return nil, cause }
	open := func(context.Context, string) (factory.Tail, error) { return nil, cause }
	midway := tailing(saying(cause))
	tests := []struct {
		name, path string
		open       Opener
	}{
		{"list", "/api/factories", nil},
		{"log not opened", "/api/factories/shop/logs", open},
		{"log broken", "/api/factories/shop/logs", midway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := audited(t)
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Host = "localhost"
			Handler(context.Background(), nil, list, tt.open, nil).ServeHTTP(httptest.NewRecorder(), req)
			if got := lines.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, `oops\nfactowatch`) {
				t.Errorf("logged %q", got)
			}
		})
	}
}
