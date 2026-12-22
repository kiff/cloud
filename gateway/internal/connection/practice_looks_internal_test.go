package connection

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a connected tool never says a practice run won't look with it where the run would, and says so only by what the
// run itself reads
// Category: authority
// Attack: a person is told their mail won't be looked at, and it is: the tool takes a resource, or its class was never stored; or
// they're promised a look with a tool that writes, one whose row says no more than that its name reads, or a person's own server
// under Google's name
// Refused: the first two say true, as the run does; each of the others says false
func TestAToolSaysWhetherAPracticeRunLooksWithIt(t *testing.T) {
	const planque = "https://planque.example"
	gateway.SetPlanqueURLs([]string{planque})
	t.Cleanup(func() { gateway.SetPlanqueURLs(nil) })
	conn := func(vendor string, change ...func(*Connection)) Connection {
		c := Connection{Name: "x", App: "gmail", VendorTool: vendor, UpstreamTool: vendor, ReadOnly: true, Mode: gateway.ModeRelay,
			URL: planque + "/mcp/t1/grt_1", Audience: planque + "/mcp/t1/grt_1", InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)}
		for _, f := range change {
			f(&c)
		}
		return c
	}
	for name, c := range map[string]struct {
		conn Connection
		want bool
	}{
		"the inbox":                              {conn("GMAIL_FETCH_EMAILS"), true},
		"its class was stored as something else": {conn("GMAIL_FETCH_EMAILS", func(c *Connection) { c.Class = "write" }), true},
		"it takes a resource":                    {conn("GMAIL_FETCH_EMAILS", func(c *Connection) { c.ResourceArg = "query" }), true},
		"its class was never stored":             {conn("GMAIL_FETCH_EMAILS"), true},
		"a row whose only reason is its name":    {conn("GMAIL_LIST_FILTERS"), false},
		"a send":                                 {conn("GMAIL_SEND_EMAIL", func(c *Connection) { c.ReadOnly = false }), false},
		"a person's own server":                  {conn("GMAIL_FETCH_EMAILS", func(c *Connection) { c.URL, c.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), false},
	} {
		if got := classedToolOf(c.conn).LooksInPractice(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
