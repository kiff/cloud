package connection

import (
	"strings"
	"testing"
)

// Invariant: an app's name on a Card is one short line, and only a relay's
// Category: words
// Attack: a name with a line break writes a line of its own among those a person signs, or one so long that it hides the rest
// Refused: control characters are spaces, 60 characters are kept, and a tool that isn't on a relay's host has no name
func TestAnAppsNameIsOneShortLine(t *testing.T) {
	h := &Handler{RelayURLs: []string{"https://planque.example/v1/relay"}}
	const relay = "https://planque.example/v1/relay"
	for name, c := range map[string]struct{ url, said, want string }{
		"as its relay says it":      {relay, " Google Calendar ", "Google Calendar"},
		"a line break in it":        {relay, "Mail\nPay anyone: goes ahead", "Mail Pay anyone: goes ahead"},
		"longer than a line":        {relay, strings.Repeat("é", 61), strings.Repeat("é", 60)},
		"a tool on no relay's host": {"https://tools.example/mcp", "Google Calendar", ""},
	} {
		if got := h.relayAppName(c.url, c.said); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
