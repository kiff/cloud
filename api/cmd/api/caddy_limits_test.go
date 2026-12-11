package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Caddy, in front of the API, refuses a body over the API's own cap, so a
// body that large never reaches the API at all.
func TestCaddyHoldsTheAPIsBodyCap(t *testing.T) {
	conf := caddyfile(t)
	const site = "api.kiff.dev"
	block := block(t, conf, "\n"+site+" {\n")
	i := strings.Index(block, "request_body {")
	if i < 0 {
		t.Fatal("api.kiff.dev has no request_body cap")
	}
	f := strings.Fields(strings.SplitN(block[i:], "max_size", 2)[1])
	if len(f) == 0 {
		t.Fatal("api.kiff.dev's request_body has no max_size")
	}
	n, ok := strings.CutSuffix(f[0], "MiB")
	if !ok {
		t.Fatalf("api.kiff.dev's max_size is %q, want it in MiB", f[0])
	}
	mib, err := strconv.Atoi(n)
	if err != nil {
		t.Fatal(err)
	}
	if got := int64(mib) << 20; got != maxRequestBody {
		t.Fatalf("Caddy caps the API's bodies at %d bytes, the API at %d", got, maxRequestBody)
	}
}

// Caddy bounds how long a caller takes to send a request (its headers, then
// its body, as the API does) and closes idle connections, and sets no write
// timeout, which would end the API's event stream and the gateway's MCP
// stream at its limit.
func TestCaddysTimeoutsLeaveStreamsAlone(t *testing.T) {
	conf := caddyfile(t)
	global := block(t, conf, "\n{\n")
	i := strings.Index(global, "timeouts {")
	if i < 0 {
		t.Fatal("Caddy's servers set no timeouts")
	}
	timeouts := global[i:]
	timeouts = timeouts[:strings.Index(timeouts, "}")]
	for _, want := range []string{"read_header ", "read_body ", "idle "} {
		if !strings.Contains(timeouts, want) {
			t.Errorf("Caddy's timeouts have no %s", strings.TrimSpace(want))
		}
	}
	if strings.Contains(timeouts, "write") {
		t.Error("Caddy sets a write timeout, which ends a stream at its limit")
	}
}

func caddyfile(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../scripts/caddy/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	// A commented-out directive is no directive.
	var b strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		b.WriteString(line + "\n")
	}
	return "\n" + b.String()
}

// block is the text after start, up to the next closing brace at the start
// of a line.
func block(t *testing.T, conf, start string) string {
	t.Helper()
	i := strings.Index(conf, start)
	if i < 0 {
		t.Fatalf("the Caddyfile has no %q", strings.TrimSpace(start))
	}
	rest := conf[i+len(start):]
	end := strings.Index(rest, "\n}\n")
	if end < 0 {
		t.Fatalf("%q doesn't close", strings.TrimSpace(start))
	}
	return rest[:end]
}

// caddyUpstreamIdle is how long Caddy's reverse_proxy keeps an idle
// connection to an upstream when the Caddyfile doesn't set it (its
// transport's keepalive default: IdleConnTimeout in
// modules/caddyhttp/reverseproxy/httptransport.go, read at v2.11.3, the
// version on KIFF's box). Read it again when the box's Caddy moves.
const caddyUpstreamIdle = 2 * time.Minute

// Caddy closes an idle connection to the API before the API does, so Caddy
// never sends a request on a connection the API is closing.
func TestCaddyClosesAnIdleConnectionBeforeTheAPI(t *testing.T) {
	conf := caddyfile(t)
	if strings.Contains(conf, "keepalive") {
		t.Fatal("the Caddyfile sets an upstream keepalive: hold apiIdleTimeout above it here")
	}
	if apiIdleTimeout <= caddyUpstreamIdle {
		t.Fatalf("the API closes an idle connection at %v, no later than Caddy's %v", apiIdleTimeout, caddyUpstreamIdle)
	}
}
