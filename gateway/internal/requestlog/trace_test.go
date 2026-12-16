package requestlog_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/requestlog"
)

var hex16 = regexp.MustCompile(`^[0-9a-f]{16}$`)

// served runs one request with traceparent tp through Wrap; the handler logs
// one line through the request's context, as the call-outcome line does.
func served(t *testing.T, tp string) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(requestlog.Handler(slog.NewJSONHandler(&buf, nil)))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "gateway: call outcome", "event", "gateway_call_outcome")
	})
	r := httptest.NewRequest("POST", "/mcp", nil)
	if tp != "" {
		r.Header.Set("traceparent", tp)
	}
	requestlog.Wrap(logger, mux).ServeHTTP(httptest.NewRecorder(), r)
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		out = append(out, m)
	}
	if strings.Contains(buf.String(), "person@x.y") {
		t.Errorf("a raw header reached the log: %s", buf.String())
	}
	return out
}

// The caller's trace is on the call-outcome line and on the request's
// summary, with one span of this hop's own and the caller's as parent.
func TestTheCallersTraceIsOnEveryLineOfTheRequest(t *testing.T) {
	lines := served(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	if len(lines) != 2 {
		t.Fatalf("%d lines, want the outcome and the summary", len(lines))
	}
	outcome, summary := lines[0], lines[1]
	for _, l := range lines {
		if l["trace"] != "4bf92f3577b34da6a3ce929d0e0e4736" {
			t.Errorf("a line without the caller's trace: %v", l)
		}
		if sp, _ := l["span"].(string); !hex16.MatchString(sp) || sp == "00f067aa0ba902b7" {
			t.Errorf("the span isn't this hop's own: %v", l["span"])
		}
	}
	if outcome["span"] != summary["span"] || summary["parent"] != "00f067aa0ba902b7" {
		t.Errorf("outcome %v and summary %v don't share this hop's span under the caller's", outcome, summary)
	}
}

// A malformed header makes a new trace and is never logged.
func TestAMalformedTraceparentMakesANewTrace(t *testing.T) {
	for _, bad := range []string{"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-person@x.y", "person@x.y", ""} {
		for _, l := range served(t, bad) {
			if tr, _ := l["trace"].(string); len(tr) != 32 || tr == "4bf92f3577b34da6a3ce929d0e0e4736" {
				t.Errorf("%q: the trace isn't a new one: %v", bad, l["trace"])
			}
			if _, ok := l["parent"]; ok {
				t.Errorf("%q: a parent was taken: %v", bad, l)
			}
		}
	}
}
