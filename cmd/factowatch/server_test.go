package main

import (
	"net/http"
	"testing"
	"time"
)

// Without them a client that sends its request slowly, or never reads the
// answer, holds a connection for as long as it likes. The log route lifts the
// write deadline itself.
func TestServerTimeouts(t *testing.T) {
	srv := newServer(http.NotFoundHandler())
	for name, timeout := range map[string]time.Duration{
		"read header": srv.ReadHeaderTimeout, "read": srv.ReadTimeout,
		"write": srv.WriteTimeout, "idle": srv.IdleTimeout,
	} {
		if timeout <= 0 {
			t.Errorf("no %s timeout", name)
		}
	}
}
