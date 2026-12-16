package halts_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/halts"
	"github.com/kiff/cloud/api/internal/requestlog"
)

// A halt confirmed while KIFF serves a request asks each planque on that
// request's trace, through the client production uses (HTTP nil): the
// traceparent names the trace, with KIFF's own span as its parent.
func TestConfirmSendsTheRequestsTraceToPlanque(t *testing.T) {
	var sent string
	planque := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("traceparent")
		_ = json.NewEncoder(w).Encode(map[string]bool{"seen": true})
	}))
	defer planque.Close()
	p := &halts.Planques{URLs: []string{planque.URL}}
	var span string
	api := requestlog.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tr, _ := requestlog.TraceFrom(r.Context())
		span = tr.Span
		if err := p.Confirm(r.Context(), "t1", "refund-agent", time.Now()); err != nil {
			t.Error(err)
		}
	}), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	r := httptest.NewRequest("POST", "/v1/halt", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	api.ServeHTTP(httptest.NewRecorder(), r)
	if want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + span + "-01"; sent != want || span == "" {
		t.Fatalf("planque got traceparent %q, want %q", sent, want)
	}
	if strings.Contains(sent, "00f067aa0ba902b7") {
		t.Fatalf("planque got the caller's span, not KIFF's own: %q", sent)
	}
}
