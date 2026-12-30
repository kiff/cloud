package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/region"
	"github.com/kiff/cloud/api/internal/requestlog"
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
	// apiIdleTimeout bounds a kept-alive connection between requests. It's
	// longer than Caddy keeps an idle connection to the API (2 minutes, its
	// reverse_proxy default), so Caddy always closes first: a request Caddy
	// sends on a connection the API closed at that instant would fail (502).
	apiIdleTimeout = 3 * time.Minute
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

// apiFront is what the server answers with, around the API's routes: each
// request logged (requestlog), tafs on the web's CORS (handlers.WebCORS,
// outside the gate so a refusal is readable too), session routes checked by
// country (gate), and every body capped. main builds the server from it, and
// so do the tests.
func apiFront(routes http.Handler, gate *region.Gate, tafsWeb string, logger *slog.Logger) http.Handler {
	return requestlog.Wrap(handlers.WebCORS(tafsWeb, gate.Wrap(capBodies(routes))), logger)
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
