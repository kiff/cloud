package requestlog_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/requestlog"
)

// A caller's W3C traceparent gives the line its trace, with this hop's own
// span and the caller's as parent; the request's context carries it on.
func TestTheCallersTraceIsLoggedAndCarriedOn(t *testing.T) {
	var buf bytes.Buffer
	var seen requestlog.Trace
	h := requestlog.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = requestlog.TraceFrom(r.Context())
	}), slog.New(slog.NewJSONHandler(&buf, nil)))
	r := httptest.NewRequest("GET", "/v1/me", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	h.ServeHTTP(httptest.NewRecorder(), r)
	l := lines(t, &buf)[0]
	if l["trace"] != "4bf92f3577b34da6a3ce929d0e0e4736" || l["parent"] != "00f067aa0ba902b7" {
		t.Errorf("the line doesn't carry the caller's trace and parent: %v", l)
	}
	if l["span"] == "00f067aa0ba902b7" || !hex16.MatchString(l["span"].(string)) {
		t.Errorf("the span isn't this hop's own: %v", l["span"])
	}
	if seen.ID != "4bf92f3577b34da6a3ce929d0e0e4736" || seen.Span != l["span"] {
		t.Errorf("the handler's context carries %+v, not the line's trace", seen)
	}
}

// Anything but the W3C shape is dropped for a new trace, and the raw header
// appears nowhere: not in the line, not as the trace.
func TestAMalformedHeaderMakesANewTraceAndIsNeverLogged(t *testing.T) {
	for _, bad := range []string{
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",            // another version
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01",            // an all-zero trace
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",            // an all-zero parent
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",            // upper case
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-person@x.y", // anything after
		"ana@example.com",
	} {
		var buf bytes.Buffer
		h := requestlog.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), slog.New(slog.NewJSONHandler(&buf, nil)))
		r := httptest.NewRequest("GET", "/v1/me", nil)
		r.Header.Set("traceparent", bad)
		h.ServeHTTP(httptest.NewRecorder(), r)
		l := lines(t, &buf)[0]
		if _, ok := l["parent"]; ok {
			t.Errorf("%q: a malformed header was taken as the parent: %v", bad, l)
		}
		if tr, _ := l["trace"].(string); !hex32.MatchString(tr) || strings.Contains(strings.ToLower(bad), tr) {
			t.Errorf("%q: the trace isn't a new one: %v", bad, l["trace"])
		}
		for _, part := range []string{bad, "person@x.y", "ana@example.com", "4BF92F"} {
			if strings.Contains(buf.String(), part) {
				t.Errorf("%q: the raw header reached the log (%q)", bad, part)
			}
		}
	}
}

// Onward sends the trace to our next service, with this hop's span as the
// parent; with no trace in the context it adds nothing.
func TestOnwardSendsTheTraceToOurNextService(t *testing.T) {
	var got []string
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("traceparent"))
	}))
	defer next.Close()
	c := &http.Client{Transport: requestlog.Onward{}}
	h := requestlog.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", next.URL, nil)
		if res, err := c.Do(req); err == nil {
			res.Body.Close()
		}
	}), slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
	r := httptest.NewRequest("GET", "/v1/me", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if len(got) != 1 || !strings.HasPrefix(got[0], "00-4bf92f3577b34da6a3ce929d0e0e4736-") || strings.Contains(got[0], "00f067aa0ba902b7") {
		t.Errorf("our next service got %q, want the trace with this hop's span as parent", got)
	}
	req, _ := http.NewRequest("GET", next.URL, nil)
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
	}
	if len(got) != 2 || got[1] != "" {
		t.Errorf("a call with no trace in its context sent %q", got)
	}
}
