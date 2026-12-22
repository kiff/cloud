package gateway

import (
	"encoding/json"
	"io/fs"
	"testing"
)

// Invariant: a practice run reads for real only what KIFF is sure only reads
// Category: authority
// Attack: a tool with only a read-only hint, the app's own or a catalogue's, which may start a job or an export; one that takes
// a reviewed read's name on another app; one whose row says no more than that its name reads; one a row says writes; a server that isn't planque's; a browser's step; a read that
// asks its owner or reaches someone
// Refused: none is read; a read whose row says which vendor call it makes, and where that's written, is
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
		"a reviewed row":                    {tool("gmail", "GMAIL_FETCH_EMAILS"), true},
		"a row whose only reason is a name": {tool("gmail", "GMAIL_LIST_FILTERS"), false},
		"a calendar's events, whose answer may carry a meeting link": {tool("outlook", "OUTLOOK_LIST_EVENTS"), false},
		"a reviewed row that writes":                                 {tool("gmail", "GMAIL_SEND_EMAIL"), false},
		"read-only by a hint, no row":                                {tool("acme", "ACME_LIST_CONTACTS"), false},
		"the row's name on another app":                              {tool("acme", "GMAIL_FETCH_EMAILS"), false},
		"not one of planque's grants":                                {tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.UpstreamURL, x.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), false},
		"a pinned read reviewed another way":                         {pinnedCharge("GetChargesCharge"), false},
		"a browser's step":                                           {tool("browser", "browse_read"), false},
		"the relay doesn't mark it read-only":                        {tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.ReadOnly = false }), false},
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

// A row that says which call a tool makes says it whole, on a tool that only reads, or the gateway doesn't start.
func TestALookSaysItsCallItsPageAndHowWeKnow(t *testing.T) {
	good := looks{Call: "GET /v1/things", Page: "https://vendor.example/reference/things", Known: "matched"}
	if msg := good.fault(ClassRead); msg != "" {
		t.Fatalf("a whole one: %s", msg)
	}
	const filter, filterPage = "POST /v4/spreadsheets/{spreadsheetId}/values:batchGetByDataFilter", "https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets.values/batchGetByDataFilter"
	if msg := (looks{Call: filter, Page: filterPage, Known: "matched"}).fault(ClassRead); msg != "" {
		t.Fatalf("a POST named in code: %s", msg)
	}
	for name, l := range map[string]looks{
		"a POST named in code, on another page": {Call: filter, Page: good.Page, Known: good.Known},
		"an append beside it":                   {Call: "POST /v4/spreadsheets/{spreadsheetId}/values/{range}:append", Page: filterPage, Known: good.Known},
		"no call":                               {Page: good.Page, Known: good.Known},
		"no path":                               {Call: "GET", Page: good.Page, Known: good.Known},
		"a call that deletes":                   {Call: "DELETE /v1/things", Page: good.Page, Known: good.Known},
		"a POST on the row's own word":          {Call: "POST /v1/things/search", Page: good.Page, Known: good.Known},
		"no page":                               {Call: good.Call, Known: good.Known},
		"no way we know":                        {Call: good.Call, Page: good.Page},
		"known by its name":                     {Call: good.Call, Page: good.Page, Known: "named"},
	} {
		if l.fault(ClassRead) == "" {
			t.Errorf("%s: taken", name)
		}
	}
	for _, c := range []Class{ClassWrite, ClassIrreversible, ClassDelete, ClassMoney} {
		if good.fault(c) == "" {
			t.Errorf("on a tool classed %s: taken", c)
		}
	}
}

// Over every reviewed tool: where a practice run looks, the tool said so before it.
func TestNoToolSaysNoWhereAPracticeRunLooks(t *testing.T) {
	besidePlanque(t)
	entries, err := fs.ReadDir(classFiles, "classes")
	if err != nil {
		t.Fatal(err)
	}
	looked := 0
	for _, e := range entries {
		var tb ClassTable
		if raw, err := fs.ReadFile(classFiles, "classes/"+e.Name()); err != nil || json.Unmarshal(raw, &tb) != nil {
			t.Fatal(e.Name(), err)
		}
		for _, row := range tb.Tools {
			for _, resource := range []string{"", "id"} {
				tool := asPlanqueGrant(Tool{Name: "x", App: tb.App, VendorTool: row.Name, UpstreamTool: row.Name, ReadOnly: true, ResourceArg: resource,
					InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)})
				params, err := tool.params(map[string]any{"id": "1"})
				if err != nil || !tool.surelyReads(params) {
					continue
				}
				looked++
				if !tool.LooksInPractice() {
					t.Errorf("%s %s, resource %q: the run looks and the tool said no", tb.App, row.Name, resource)
				}
			}
		}
	}
	if looked == 0 {
		t.Fatal("no reviewed tool is looked with")
	}
}
