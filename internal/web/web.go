// Package web serves factowatch over HTTP.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/EnO33/factowatch/internal/factory"
	"github.com/EnO33/factowatch/internal/parser"
)

// static holds the page: it needs nothing from outside the binary.
//
//go:embed static
var static embed.FS

// Lister returns the factories as they are now.
type Lister func(context.Context) ([]factory.Factory, error)

// Opener returns the log of the factory named by id, or factory.ErrUnknown.
type Opener func(ctx context.Context, id string) (factory.Tail, error)

// Historian returns what the factory named by id did since a time, or
// factory.ErrUnknown.
type Historian func(ctx context.Context, id string, since time.Time) (parser.Timeline, error)

// Handler routes every request factowatch answers. All routes are read only.
// The log streams end once shutdown is over.
func Handler(shutdown context.Context, list Lister, open Opener, history Historian) http.Handler {
	// Sub only fails on an invalid path, and this one is a constant.
	page, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(page))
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
		writeJSON(w, "factories", factories)
	})
	mux.HandleFunc("GET /api/factories/{id}/logs", logStream(shutdown, open))
	mux.HandleFunc("GET /api/factories/{id}/timeline", timeline(history))
	return localOnly(hardened(mux))
}

// timeline answers for the last day, or since the time the query gives.
func timeline(history Historian) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		since := time.Now().Add(-24 * time.Hour)
		if asked := r.URL.Query().Get("since"); asked != "" {
			var err error
			if since, err = time.Parse(time.RFC3339, asked); err != nil {
				http.Error(w, "since is not an RFC3339 time", http.StatusBadRequest)
				return
			}
		}
		did, err := history(r.Context(), r.PathValue("id"), since)
		if err != nil {
			refuse(w, r.PathValue("id"), err)
			return
		}
		writeJSON(w, "timeline", did)
	}
}

// refuse answers for a factory whose log cannot be given. The cause, which may
// say much about the host, is only logged.
func refuse(w http.ResponseWriter, id string, err error) {
	if errors.Is(err, factory.ErrUnknown) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	log.Printf("factowatch: logs of %q: %v", id, err)
	http.Error(w, "cannot read the logs", http.StatusBadGateway)
}

// writeJSON answers with value, what naming it in an error.
func writeJSON(w http.ResponseWriter, what string, value any) {
	// Encoded before answering, so that a failure is not sent as an empty 200.
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(value); err != nil {
		http.Error(w, fmt.Sprintf("encode %s: %v", what, err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	// A failed write means the client is gone: there is nobody to tell.
	_, _ = body.WriteTo(w)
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

// hardened tells the browser to load and run only what this server sends as a
// file: markup slipped into the page could not run a script or call elsewhere.
func hardened(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
