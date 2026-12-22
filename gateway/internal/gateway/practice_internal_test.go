package gateway

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a practice run reads for real only what KIFF is sure only reads
// Category: authority
// Attack: a tool with only the app's own read-only hint; one a catalogue marks read-only that starts a job, an export or a
// watch, or marks a mail read; one whose name says it writes; a server that isn't planque's; a browser's step; a read that
// hands out access or reaches someone
// Refused: none is read; a reviewed row, an operation's method, or a pinned catalogue beside a name that agrees is
func TestAPracticeRunReadsOnlyWhatKIFFIsSureOf(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	const pinned = contract.ReadMarkCatalogue + "20251201_00"
	grant := testPlanque + "/mcp/acct/grt_1"
	tool := func(app, vendor, mark string, change ...func(*Tool)) Tool {
		x := Tool{Name: "x", App: app, VendorTool: vendor, UpstreamTool: vendor, ReadOnly: true, ReadMark: mark, UpstreamURL: grant, Audience: grant, Mode: ModeRelay,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)}
		for _, f := range change {
			f(&x)
		}
		return x
	}
	const cal = "hubspot"
	for name, c := range map[string]struct {
		tool Tool
		sure bool
	}{
		"a reviewed row, no mark kept":        {tool("gmail", "GMAIL_FETCH_EMAILS", ""), true},
		"a list of contacts, pinned":          {tool(cal, "HUBSPOT_LIST_CONTACTS", pinned), true},
		"an operation's own method":           {tool("", "list_tickets", contract.ReadMarkMethod), true},
		"the app's own hint alone":            {tool(cal, "HUBSPOT_LIST_CONTACTS", ""), false},
		"a mark KIFF doesn't know":            {tool(cal, "HUBSPOT_LIST_CONTACTS", "server"), false},
		"a catalogue with no version":         {tool(cal, "HUBSPOT_LIST_CONTACTS", contract.ReadMarkCatalogue), false},
		"it watches":                          {tool(cal, "HUBSPOT_LIST_CONTACTS_WATCH", pinned), false},
		"it exports":                          {tool("acme", "ACME_GET_EXPORT", pinned), false},
		"it lists what's marked":              {tool("acme", "ACME_LIST_MARKED", pinned), false},
		"its name writes":                     {tool("acme", "ACME_CREATE_TICKET", pinned), false},
		"not one of planque's grants":         {tool(cal, "HUBSPOT_LIST_CONTACTS", pinned, func(x *Tool) { x.UpstreamURL, x.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), false},
		"a browser's step":                    {tool("browser", "browse_read", pinned), false},
		"the relay doesn't mark it read-only": {tool(cal, "HUBSPOT_LIST_CONTACTS", pinned, func(x *Tool) { x.ReadOnly = false }), false},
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
