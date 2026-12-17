package connection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"testing"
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
