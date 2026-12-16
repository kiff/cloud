package kiffapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/requestlog"
)

// A call the gateway makes to KIFF's api while it serves a request goes on
// that request's trace, through the client production uses (New with nil).
func TestTheGatewaysCallsToKIFFCarryTheTrace(t *testing.T) {
	var sent string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.Header.Get("traceparent")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer api.Close()
	c := kiffapi.New(api.URL, nil)
	var span string
	gw := requestlog.Wrap(slog.New(slog.NewJSONHandler(io.Discard, nil)), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tr, _ := requestlog.TraceFrom(r.Context())
		span = tr.Span
		_, _ = c.Me(r.Context(), "key")
	}))
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	gw.ServeHTTP(httptest.NewRecorder(), r)
	if want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + span + "-01"; span == "" || sent != want {
		t.Fatalf("KIFF's api got traceparent %q, want %q", sent, want)
	}
}
