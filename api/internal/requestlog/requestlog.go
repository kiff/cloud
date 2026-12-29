// Package requestlog writes one line per API request once it's answered:
// its trace (trace.go), the route it matched, its status and how long it
// took. A route is the
// pattern a ServeMux matched ("GET /v1/agents/{id}"), never the path, so no
// id, tenant, subject, header or body is ever in the line. Before it, KIFF's
// log had a line for each gateway call and none for the apps' own reads, so
// what KIFF answered a phone's draft read couldn't be told. A request turned
// away at the door also says which route it asked for (Asked).
package requestlog

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// Msg is the line's message, for a log filter: { $.msg = "api_request" }.
const Msg = "api_request"

// unmatched is the route of a request no mux matched (its 404 or 405).
const unmatched = "unmatched"

// quiet are the routes not logged: the load balancer's health checks, every
// few seconds, which say nothing about the apps.
var quiet = map[string]bool{"GET /healthz": true}

// StackHeader is where one of our own servers says that it's the test stack's: that stack asks this same KIFF, and an alarm on
// what our servers are refused must not ring for a test. The line has "from": "test" then.
//
// It's a label for the log, never an authority: nothing is allowed, refused or looked up by it. A caller that sends it takes
// only its own lines out of such an alarm. One that sends nothing, or any other value, is counted as production's, so a server
// that forgets to say it rings the alarm and never silences it; and the value itself is never logged.
const (
	StackHeader = "KIFF-Caller-Stack"
	testStack   = "test"
)

func fromTest(r *http.Request) bool { return r.Header.Get(StackHeader) == testStack }

// carried is what kind of credential r came with, by its form alone: "key" for one of KIFF's own (auth.APIKeyPrefix), as our
// servers and any agent carry, "session" for any other, a person's, as the apps carry, and "" for none, which the line leaves out. It's read before anybody has
// checked it, so it says what was sent and never who sent it, and the credential itself is never logged. An app sends a trace's
// parent too, so without this a line can't tell an app that was turned away from a server of ours that was.
func carried(r *http.Request) string {
	scheme, token, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	switch token = strings.TrimSpace(token); {
	case !strings.EqualFold(scheme, "bearer") || token == "":
		return ""
	case strings.HasPrefix(token, auth.APIKeyPrefix):
		return "key"
	}
	return "session"
}

type ctxKey struct{}

// holder carries the route out of the mux nearest the handler, and the one a request turned away before it asked for.
type holder struct{ route, asked string }

// Wrap logs each request h answers. The route is what the mux nearest the
// handler matched (Mark), else what h's own mux matched.
func Wrap(h http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		held := &holder{}
		tr := traceOf(r)
		ctx := context.WithValue(context.WithValue(r.Context(), ctxKey{}, held), traceKey{}, tr)
		r = r.WithContext(ctx)
		sw := &statusWriter{ResponseWriter: w}
		h.ServeHTTP(sw, r)
		route := held.route
		if route == "" {
			// A ServeMux sets the pattern on the request it serves.
			route = r.Pattern
		}
		if route == "" {
			route = unmatched
		}
		if quiet[route] {
			return
		}
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		attrs := []slog.Attr{slog.String("trace", tr.ID), slog.String("span", tr.Span)}
		if tr.Parent != "" {
			attrs = append(attrs, slog.String("parent", tr.Parent))
		}
		if held.asked != "" {
			attrs = append(attrs, slog.String("asked", held.asked))
		}
		if c := carried(r); c != "" {
			attrs = append(attrs, slog.String("carried", c))
		}
		if fromTest(r) {
			attrs = append(attrs, slog.String("from", testStack))
		}
		logger.LogAttrs(r.Context(), slog.LevelInfo, Msg, append(attrs,
			slog.String("route", route),
			slog.Int("status", status),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()))...)
	})
}

// Asked has the line of a request that next turned away before mux say which of mux's routes it asked for ("asked"), as its
// pattern: "/v1/" alone is all such a line had. A request that mux served has its route, and one that mux has no route for
// says nothing more.
func Asked(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if held, ok := r.Context().Value(ctxKey{}).(*holder); ok && held.route == "" {
			_, held.asked = mux.Handler(r)
		}
	})
}

// Mark has the route of a request mux serves be the pattern mux matched,
// unless a mux nearer the handler set it first. Use it on a sub-mux behind a
// middleware that copies the request (WithContext): the pattern is set on
// the copy, which Wrap never sees.
func Mark(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
		if held, ok := r.Context().Value(ctxKey{}).(*holder); ok && held.route == "" && r.Pattern != "" {
			held.route = r.Pattern
		}
	})
}

// statusWriter keeps the status the handler answered with.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// Flush keeps a stream (GET /v1/me/stream) flushing through the writer.
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
