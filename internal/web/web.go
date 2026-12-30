// Package web serves factowatch over HTTP.
package web

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/EnO33/factowatch/internal/factory"
)

// Lister returns the factories as they are now.
type Lister func(context.Context) ([]factory.Factory, error)

// Handler routes every request factowatch answers. All routes are read only.
func Handler(list Lister) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		// A failed write means the client is gone: there is nobody to tell.
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /api/factories", func(w http.ResponseWriter, r *http.Request) {
		factories, err := list(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// The values always encode, so only the write can fail: the client is gone.
		_ = json.NewEncoder(w).Encode(factories)
	})
	return localOnly(mux)
}

// localOnly refuses a Host that does not name this machine. Without it a web page
// could read the logs by pointing its own domain at 127.0.0.1 (DNS rebinding).
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil { // no port
			host = strings.TrimSuffix(strings.TrimPrefix(r.Host, "["), "]")
		}
		if ip := net.ParseIP(host); !strings.EqualFold(host, "localhost") && !ip.IsLoopback() {
			http.Error(w, "host is not local", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
