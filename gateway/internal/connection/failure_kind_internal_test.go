package connection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/mcp"
)

// A failed relay list is logged with its relay's host and why, in words that
// carry nothing of the request: never the URL's path or query, the key, or
// the error's own text.
// Refused: a log line that says the URL's path or query, or the error's text
func TestAFailedListSaysItsHostAndWhyAndNothingElse(t *testing.T) {
	for err, want := range map[error]string{
		context.DeadlineExceeded:                         "timeout",
		fmt.Errorf("list: %w", context.DeadlineExceeded): "timeout",
		errors.New("status 401"):                         "status 401",
		fmt.Errorf("status 502: %w", errors.New("x")):    "status 502",
		// As the relay client wraps them, at each step of a list.
		fmt.Errorf("discover: %w", errors.New("status 401")):                                                           "status 401",
		fmt.Errorf("initialize: %w", errors.New("status 500")):                                                         "status 500",
		fmt.Errorf("initialized: %w", fmt.Errorf("status 403: %w", errors.New("x"))):                                   "status 403",
		fmt.Errorf("tools/list: answer 502"):                                                                           "status 502",
		fmt.Errorf("tools/list: answer 200 unreadable"):                                                                "status 200 unreadable",
		errors.New("statuses 4011 at https://relay.test/status/401x?key=do-not-log-me"):                                "error",
		&url.Error{Op: "Post", URL: "https://relay.test/mcp?key=do-not-log-me", Err: errors.New("connection refused")}: "unreachable",
		errors.New("relay down at https://relay.test/mcp?key=do-not-log-me"):                                           "error",
	} {
		if got := failureKind(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
	var out bytes.Buffer
	b := &Backfill{Logger: slog.New(slog.NewTextHandler(&out, nil))}
	b.logFailure(backfillRow{tenant: "t1", name: "stripe_refund", url: "https://relay.test/mcp/abc?key=do-not-log-me"},
		&url.Error{Op: "Post", URL: "https://relay.test/mcp/abc?key=do-not-log-me", Err: errors.New("connection refused")})
	line := out.String()
	if !strings.Contains(line, "host=relay.test") || !strings.Contains(line, "why=unreachable") || strings.Contains(line, "do-not-log-me") || strings.Contains(line, "/mcp") || strings.Contains(line, "refused") {
		t.Errorf("logged %q", line)
	}
}

// The backfill's own relay client, against a relay that refuses the key: its
// list fails wrapped in the step that met the answer, and the kind is still
// the relay's status.
func TestARelayRefusingTheKeyIsLoggedAsItsStatus(t *testing.T) {
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(relay.Close)
	_, err := (&mcp.Client{HTTP: relay.Client()}).ListTools(context.Background(), relay.URL+"/mcp?key=do-not-log-me", "")
	if err == nil {
		t.Fatal("a relay answering 401 listed its tools")
	}
	if got := failureKind(err); got != "status 401" {
		t.Fatalf("%q: %q, want status 401", err, got)
	}
}
