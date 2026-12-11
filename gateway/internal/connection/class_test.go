package connection

import "testing"

// A connector's app is kept only as a slug, so a name that isn't one never
// selects a class table.
func TestAnAppIsKeptOnlyAsASlug(t *testing.T) {
	for in, want := range map[string]string{
		"qonto": "qonto", " Qonto ": "qonto", "google-sheets": "google-sheets",
		"": "", "qonto/../x": "", "qo nto": "", "qonto\n": "qonto", "a" + string(make([]byte, 40)): "",
	} {
		if got := appSlug(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestAnAppIsKeptOnlyForAToolOnAVendorRelay(t *testing.T) {
	h := &Handler{RelayURLs: []string{"https://relay.example.com"}}
	if got := h.relayApp("https://relay.example.com/mcp", "Qonto"); got != "qonto" {
		t.Fatalf("a relay's tool: app %q, want qonto", got)
	}
	if got := h.relayApp("https://other.example.com/mcp", "qonto"); got != "" {
		t.Fatalf("a tool registered straight to KIFF: app %q, want none", got)
	}
}

func TestAToolIsOnARelayOnlyOnItsHost(t *testing.T) {
	h := &Handler{RelayURLs: []string{"https://relay.example.com"}}
	if !h.onRelay("https://relay.example.com/mcp") || h.onRelay("https://other.example.com/mcp") {
		t.Fatal("onRelay must hold only for the relay's host")
	}
}

// Invariant: only a tool on a vendor relay's host (planque's) keeps the browser app, so a server registered straight to KIFF can't name its tool browse_act under the browser table and have its steps lower the class
// Category: authority
// Attack: a person's own MCP server names its tool browse_act and its app browser, so its calls with submits false class as writes
// Refused: a tool registered outside a relay's host keeps no app, so it keeps the universal class
func TestOnlyARelaysToolIsTheBrowserApp(t *testing.T) {
	h := &Handler{RelayURLs: []string{"https://relay.example.com"}}
	if got := h.relayApp("https://relay.example.com/mcp", "browser"); got != "browser" {
		t.Fatalf("the relay's browser tool: app %q", got)
	}
	// Plain http never gets here in production: the egress policy refuses a
	// tool URL that isn't https (egress.go).
	for _, u := range []string{"https://other.example.com/mcp", "https://relay.example.com.evil.example/mcp", "https://evil.example/relay.example.com/mcp"} {
		if got := h.relayApp(u, "browser"); got != "" {
			t.Fatalf("%s naming the browser app: %q, want none", u, got)
		}
	}
}

// The Eval's fake desk's app is a relay's only, as the browser's is: no
// other server or caller can name it to have its tools classed by the desk's
// reviewed table.
// Category: authority
// Attack: a person's own server names its app kiff-eval-desk and its send postReply, so its calls run within a Card's count
// Refused: a tool registered outside a relay's host keeps no app, so it keeps the universal class
func TestOnlyARelaysToolIsTheEvalDesk(t *testing.T) {
	h := &Handler{RelayURLs: []string{"https://relay.example.com"}}
	if got := h.relayApp("https://relay.example.com/mcp/t/grt_1", "kiff-eval-desk"); got != "kiff-eval-desk" {
		t.Fatalf("the relay's desk tool: app %q", got)
	}
	for _, u := range []string{"https://other.example.com/mcp", "https://relay.example.com.evil.example/mcp", "https://evil.example/relay.example.com/mcp", "https://user@evil.example/mcp"} {
		if got := h.relayApp(u, "kiff-eval-desk"); got != "" {
			t.Fatalf("%s naming the desk's app: %q, want none", u, got)
		}
	}
}
