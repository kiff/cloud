package gateway

import (
	"encoding/json"
	"testing"
)

// Invariant: a practice run reads for real only what KIFF is sure only reads
// Category: authority
// Attack: a tool with only a read-only hint, the app's own or a catalogue's, which may start a job or an export; one that takes
// a reviewed read's name on another app; one a row says writes; a server that isn't planque's; a browser's step; a read that
// asks its owner or reaches someone
// Refused: none is read; a reviewed row's read is
func TestAPracticeRunReadsOnlyWhatKIFFIsSureOf(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	grant := testPlanque + "/mcp/acct/grt_1"
	tool := func(app, vendor string, change ...func(*Tool)) Tool {
		x := Tool{Name: "x", App: app, VendorTool: vendor, UpstreamTool: vendor, ReadOnly: true, UpstreamURL: grant, Audience: grant, Mode: ModeRelay,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)}
		for _, f := range change {
			f(&x)
		}
		return x
	}
	for name, c := range map[string]struct {
		tool Tool
		sure bool
	}{
		"a reviewed row":                      {tool("gmail", "GMAIL_FETCH_EMAILS"), true},
		"a reviewed row that writes":          {tool("gmail", "GMAIL_SEND_EMAIL"), false},
		"read-only by a hint, no row":         {tool("acme", "ACME_LIST_CONTACTS"), false},
		"the row's name on another app":       {tool("acme", "GMAIL_FETCH_EMAILS"), false},
		"not one of planque's grants":         {tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.UpstreamURL, x.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), false},
		"a browser's step":                    {tool("browser", "browse_read"), false},
		"the relay doesn't mark it read-only": {tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.ReadOnly = false }), false},
	} {
		params, err := c.tool.params(map[string]any{"id": "1"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := c.tool.surelyReads(params); got != c.sure {
			t.Errorf("%s: %v, want %v (%v)", name, got, c.sure, params)
		}
		for why, mark := range map[string]string{"asks its owner": OwnerAskParam, "reaches someone": ReachesUnboundParam} {
			marked := map[string]any{mark: "x"}
			for k, v := range params {
				marked[k] = v
			}
			if c.tool.surelyReads(marked) {
				t.Errorf("%s, but the call %s: read", name, why)
			}
		}
	}
}
