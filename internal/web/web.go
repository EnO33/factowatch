// Package web serves factowatch over HTTP.
package web

import (
	"io"
	"net/http"
)

// Handler routes every request factowatch answers. All routes are read only.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		// A failed write means the client is gone: there is nobody to tell.
		_, _ = io.WriteString(w, "ok\n")
	})
	return mux
}
