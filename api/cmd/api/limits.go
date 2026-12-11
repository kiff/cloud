package main

import (
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/handlers"
)

// The API server's own limits. Caddy in front of it holds the same body cap
// and body time (scripts/caddy/Caddyfile, pinned by caddy_limits_test.go),
// and the server keeps its own: the other services reach it on loopback,
// through no cap.
const (
	// maxRequestBody caps every request's body, whatever the route: the
	// largest a route reads (a signed decide). A route's own, lower cap
	// still applies on top of it.
	maxRequestBody = handlers.MaxDecideBody
	// apiReadHeaderTimeout and apiReadTimeout bound reading a request, its
	// headers and then its whole body.
	apiReadHeaderTimeout = 5 * time.Second
	apiReadTimeout       = 30 * time.Second
	// apiWriteTimeout bounds writing a whole answer. The live event stream
	// lifts it for itself (handlers.StreamHandler).
	apiWriteTimeout = 120 * time.Second
	// apiIdleTimeout bounds a kept-alive connection between requests.
	apiIdleTimeout = 120 * time.Second
)

// newAPIServer is the API's server on addr, with its timeouts.
func newAPIServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: apiReadHeaderTimeout,
		ReadTimeout:       apiReadTimeout,
		WriteTimeout:      apiWriteTimeout,
		IdleTimeout:       apiIdleTimeout,
	}
}

// capBodies caps every request's body at maxRequestBody: one that says it is
// larger is refused before it's read (413), and one that runs past the cap
// fails its read where the route reads it.
func capBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxRequestBody {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"error":"request_too_large"}` + "\n"))
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		}
		next.ServeHTTP(w, r)
	})
}
