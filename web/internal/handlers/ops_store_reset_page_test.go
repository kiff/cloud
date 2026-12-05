package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The Reset store billing page says what the API said: its own sentence for a refusal or a failure, and a fixed
// sentence when the answer has none or the API can't be reached. Never the request's path, the API's address or the
// answer's raw body.
func TestOpsStoreResetPageShowsOnlyTheAPIsSentence(t *testing.T) {
	const fixed = "the API didn&#39;t answer as expected; read the account again before you retry"
	cases := []struct {
		name   string
		answer func(w http.ResponseWriter)
		closed bool
		want   string
	}{
		{name: "a refusal", answer: func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"the account is on free, which no store bills: nothing was changed"}`)
		}, want: "the account is on free, which no store bills: nothing was changed"},
		{name: "a 500 with a request id", answer: func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"mutation failed; nothing was reset (request 0123456789abcdef)","request_id":"0123456789abcdef"}`)
		}, want: "mutation failed; nothing was reset (request 0123456789abcdef)"},
		{name: "a 500 that isn't JSON", answer: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `pq: password authentication failed for user "kiff" host db-internal`)
		}, want: fixed},
		{name: "no answer at all", closed: true, want: fixed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /v1/ops/tenants/{id}/store-billing/reset", func(w http.ResponseWriter, _ *http.Request) { c.answer(w) })
			srv := httptest.NewServer(mux)
			mgr := newOnboardingTestSessionManager(t)
			gated := newOpsSupportMux(t, srv, mgr)
			addr := srv.Listener.Addr().String()
			if c.closed {
				srv.Close()
			} else {
				t.Cleanup(srv.Close)
			}
			rec := opsPost(t, gated, mgr, "/ops/tenants/ten-abc/money/store-billing/reset", url.Values{
				"body": {`{"confirm":"ten-abc","reason":"review"}`}, "passkey": {"t=2026-12-04T18:00:00Z,a=e30"},
			})
			body := rec.Body.String()
			if !strings.Contains(body, "Nothing was reset: "+c.want) {
				t.Fatalf("the page doesn't say %q:\n%s", c.want, body)
			}
			for _, leak := range []string{"/v1/ops/", addr, "pq:", "db-internal", "apiclient", "dial tcp", "connection refused"} {
				if strings.Contains(body, leak) {
					t.Fatalf("the page carries %q:\n%s", leak, body)
				}
			}
		})
	}
}
