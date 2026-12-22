package connection

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a connected tool says a practice run looks with it only where the run would
// Category: authority
// Attack: a tool its class record says is money, one whose row says no more than that its name reads, one that writes, or a
// person's own server under Google's name is told to a person as something their taf will look at before they start it
// Refused: each says false; a read whose row says which vendor call it makes says true
func TestAToolSaysWhetherAPracticeRunLooksWithIt(t *testing.T) {
	const planque = "https://planque.example"
	gateway.SetPlanqueURLs([]string{planque})
	t.Cleanup(func() { gateway.SetPlanqueURLs(nil) })
	conn := func(vendor, class string, change ...func(*Connection)) Connection {
		c := Connection{Name: "x", App: "gmail", VendorTool: vendor, UpstreamTool: vendor, ReadOnly: true, Mode: gateway.ModeRelay, Class: class,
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
		"the inbox":                           {conn("GMAIL_FETCH_EMAILS", "read"), true},
		"its class record says money":         {conn("GMAIL_FETCH_EMAILS", "money"), false},
		"its class record isn't written":      {conn("GMAIL_FETCH_EMAILS", ""), false},
		"a row whose only reason is its name": {conn("GMAIL_LIST_FILTERS", "read"), false},
		"a send":                              {conn("GMAIL_SEND_EMAIL", "irreversible", func(c *Connection) { c.ReadOnly = false }), false},
		"a person's own server":               {conn("GMAIL_FETCH_EMAILS", "read", func(c *Connection) { c.URL, c.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), false},
	} {
		if got := practiceLooks(c.conn); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
