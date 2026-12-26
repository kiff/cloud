package gateway

import (
	"encoding/json"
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
	takes := func(x Tool, input string) Tool {
		x.InputSchema = json.RawMessage(`{"type":"object","properties":{"` + input + `":{"type":"string"}}}`)
		return x
	}
	for name, c := range map[string]struct {
		tool Tool
		sure bool
	}{
		"a reviewed row":                                                        {takes(tool("gmail", "GMAIL_FETCH_EMAILS"), "query"), true},
		"a row whose only reason is a name":                                     {tool("gmail", "GMAIL_LIST_FILTERS"), false},
		"a reviewed row's tool that takes an input nobody read":                 {takes(tool("gmail", "GMAIL_FETCH_EMAILS"), "mark_as_read"), false},
		"a reviewed row's tool that doesn't say what it takes":                  {tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.InputSchema = nil }), false},
		"a calendar's events, whose answer may carry a meeting link":            {tool("outlook", "OUTLOOK_LIST_EVENTS"), false},
		"a calendar's name and time zone":                                       {takes(tool("googlecalendar", "GOOGLECALENDAR_GET_CALENDAR"), "calendar_id"), true},
		"a folder found in Drive":                                               {takes(tool("googledrive", "GOOGLEDRIVE_FIND_FOLDER"), "name_contains"), true},
		"the same, in Google's one connection":                                  {takes(tool("googlesuper", "GOOGLESUPER_FIND_FOLDER"), "name_contains"), true},
		"a folder's search that has come to take which fields it answers":       {takes(tool("googledrive", "GOOGLEDRIVE_FIND_FOLDER"), "fields"), false},
		"a calendar's events, by a search, whose answer holds a meeting's code": {tool("googlecalendar", "GOOGLECALENDAR_FIND_EVENT"), false},
		"a calendar's events, which its row says are handed out whole":          {tool("googlecalendar", "GOOGLECALENDAR_EVENTS_LIST"), false},
		"a reviewed row that writes":                                            {tool("gmail", "GMAIL_SEND_EMAIL"), false},
		"read-only by a hint, no row":                                           {tool("acme", "ACME_LIST_CONTACTS"), false},
		"the row's name on another app":                                         {takes(tool("acme", "GMAIL_FETCH_EMAILS"), "query"), false},
		"not one of planque's grants":                                           {takes(tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.UpstreamURL, x.Audience = "https://mine.example/mcp", "https://mine.example/mcp" }), "query"), false},
		"a pinned read reviewed another way":                                    {pinnedCharge("GetChargesCharge"), false},
		"a browser's step":                                                      {tool("browser", "browse_read"), false},
		"the relay doesn't mark it read-only":                                   {takes(tool("gmail", "GMAIL_FETCH_EMAILS", func(x *Tool) { x.ReadOnly = false }), "query"), false},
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
	good := looks{Call: "GET /v1/things", Page: "https://vendor.example/reference/things", Known: "matched", Inputs: []string{"limit"}}
	if msg := good.fault(ClassRead); msg != "" {
		t.Fatalf("a whole one: %s", msg)
	}
	if msg := (looks{Call: good.Call, Page: good.Page, Known: good.Known, Inputs: []string{}}).fault(ClassRead); msg != "" {
		t.Fatalf("one that takes nothing, and says so: %s", msg)
	}
	const filter, filterPage = "POST /v4/spreadsheets/{spreadsheetId}/values:batchGetByDataFilter", "https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets.values/batchGetByDataFilter"
	if msg := (looks{Call: filter, Page: filterPage, Known: "matched", Inputs: good.Inputs}).fault(ClassRead); msg != "" {
		t.Fatalf("a POST named in code: %s", msg)
	}
	for name, l := range map[string]looks{
		"a POST named in code, on another page": {Call: filter, Page: good.Page, Known: good.Known, Inputs: good.Inputs},
		"an append beside it":                   {Call: "POST /v4/spreadsheets/{spreadsheetId}/values/{range}:append", Page: filterPage, Known: good.Known, Inputs: good.Inputs},
		"no call":                               {Page: good.Page, Known: good.Known, Inputs: good.Inputs},
		"no path":                               {Call: "GET", Page: good.Page, Known: good.Known, Inputs: good.Inputs},
		"a call that deletes":                   {Call: "DELETE /v1/things", Page: good.Page, Known: good.Known, Inputs: good.Inputs},
		"a POST on the row's own word":          {Call: "POST /v1/things/search", Page: good.Page, Known: good.Known, Inputs: good.Inputs},
		"no page":                               {Call: good.Call, Known: good.Known, Inputs: good.Inputs},
		"no way we know":                        {Call: good.Call, Page: good.Page, Inputs: good.Inputs},
		"known by its name":                     {Call: good.Call, Page: good.Page, Known: "named", Inputs: good.Inputs},
		"no inputs":                             {Call: good.Call, Page: good.Page, Known: good.Known},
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
