package deletionsteps_test

import (
	"crypto/ed25519"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/deletionsteps"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/requestlog"
)

// A deletion step sent while KIFF serves a request goes to the receiver on
// that request's trace, through the client production uses (Client nil).
func TestAStepSendsTheRequestsTrace(t *testing.T) {
	var sent string
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sent = r.Header.Get("traceparent") }))
	defer recv.Close()
	_, priv, _ := ed25519.GenerateKey(nil)
	rcv := deletionsteps.Receiver{ReceiverName: "tafs", URL: recv.URL + "/v1/kiff-deletion", Key: &permit.Key{ID: "k1", Priv: priv}, Iss: "https://api.kiff.dev"}
	var span string
	api := requestlog.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tr, _ := requestlog.TraceFrom(r.Context())
		span = tr.Span
		if err := rcv.Step(r.Context(), "t1", "erase"); err != nil {
			t.Error(err)
		}
	}), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	r := httptest.NewRequest("POST", "/v1/me/delete", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	api.ServeHTTP(httptest.NewRecorder(), r)
	if want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + span + "-01"; span == "" || sent != want {
		t.Fatalf("the receiver got traceparent %q, want %q", sent, want)
	}
}
