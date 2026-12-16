package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/egress"
	"github.com/kiff/cloud/gateway/internal/requestlog"
)

// A tool call carries the request's trace to planque, our own service, and
// never to a vendor's tool server: the same client calls both.
func TestTheToolClientSendsTheTraceToPlanqueAlone(t *testing.T) {
	got := map[string]string{}
	serve := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got[name] = r.Header.Get("traceparent")
		}))
	}
	planque, vendor := serve("planque"), serve("vendor")
	defer planque.Close()
	defer vendor.Close()

	hc := toolClient(egress.Policy{AllowPrivate: true}, " "+planque.URL+"/ , ")
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, u := range []string{planque.URL + "/mcp/t/g", vendor.URL + "/mcp"} {
			req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, u, strings.NewReader("{}"))
			if resp, err := hc.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	})
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	requestlog.Wrap(slog.New(slog.NewTextHandler(io.Discard, nil)), handler).ServeHTTP(httptest.NewRecorder(), r)

	if !strings.HasPrefix(got["planque"], "00-4bf92f3577b34da6a3ce929d0e0e4736-") {
		t.Errorf("planque got traceparent %q, want the request's trace", got["planque"])
	}
	if got["vendor"] != "" {
		t.Errorf("a vendor got traceparent %q, want none", got["vendor"])
	}
}
