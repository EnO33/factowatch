package web

import (
	"crypto/subtle"
	"mime"
	"net/http"
)

// maxBody bounds the body of a write request.
const maxBody = 1 << 20

// guard is the middleware of every write route: it lets through only a request
// that the page itself sent. localOnly has already checked the Host, which the
// Origin is compared with.
func guard(token string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var reason string
		switch {
		case r.Method != http.MethodPost:
			reason = "method is not POST"
		case err != nil || kind != "application/json":
			reason = "content type is not JSON"
		case r.Header.Get("Origin") != "http://"+r.Host:
			reason = "origin is not the page"
		case subtle.ConstantTimeCompare([]byte(r.Header.Get("X-FactoWatch-Token")), []byte(token)) != 1:
			reason = "token is wrong"
		default:
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			next(w, r)
			return
		}
		http.Error(w, reason, http.StatusForbidden)
	}
}
