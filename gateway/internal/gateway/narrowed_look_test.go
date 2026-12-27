package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// narrowed is a broad tool on one of planque's grants, pinned to op, that takes these inputs.
func narrowed(app, tool, op, inputs string) Tool {
	u := testPlanque + "/mcp/t1/grt_1"
	return Tool{Name: "r_x1", App: app, UpstreamTool: tool, VendorTool: tool, ReadOnly: true, Mode: ModeRelay, UpstreamURL: u, Audience: u,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + inputs + `},"additionalProperties":false}`)}
}

// Invariant: a broad tool narrowed to one operation looks where the named tool it's the same call as does, and nowhere else
// Category: authority
// Attack: the same list of payments goes ahead by one way of joining an app and asks each evening by the other; or, opened too
// wide, an operation spelled another way, one that takes an argument that brings more back, one whose named tool nobody read,
// or one off planque, whose answer comes whole, runs with no question
// Refused: the row says which arguments it holds, and each of these asks as it did
func TestANarrowedToolLooksWhereTheNamedOneDoes(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	link := func(name string) string {
		return `{"name": "` + name + `", "class": "irreversible", "kind": "hands_out", "hands_out": "link", "link_in": ["page_url", "way_in.client_secret"], "why": "Its answer carries a page that opens with no sign-in."}`
	}
	if err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_LIST_PAYMENTS"]},
		"tools": [` + link("ACME_LIST_PAYMENTS") + `, ` + link("ACME_LIST_PAGES") + `],
		"pinned_twins": [
			{"tool": "acme_api_read", "operation": "GetPayments", "twin": "ACME_LIST_PAYMENTS", "held_arguments": ["expand"], "why": "The same call."},
			{"tool": "acme_api_read", "operation": "GetPaymentsAgain", "twin": "ACME_LIST_PAYMENTS", "why": "The same call, and nobody said what it holds."},
			{"tool": "acme_api_read", "operation": "GetPages", "twin": "ACME_LIST_PAGES", "held_arguments": ["expand"], "why": "The same call, and nobody read it as a look."}]}`}); err != nil {
		t.Fatal(err)
	}
	const inputs = `"limit":{"type":"integer"},"created":{"type":"object","properties":{"gte":{"type":"integer"}},"additionalProperties":false}`
	look := narrowed("acme", "acme_api_read", "GetPayments", inputs)
	with := func(f func(*Tool)) Tool { tl := look; f(&tl); return tl }

	for why, tl := range map[string]Tool{
		"as it's registered": look,
		"its answer's shape has the link its row leaves out, and a secret there": with(func(t *Tool) {
			t.OutputSchema = json.RawMessage(`{"type":"object","properties":{"page_url":{"type":"string"},"way_in":{"type":"object","properties":{"client_secret":{"type":"string"}}}}}`)
		}),
	} {
		if c, by := tl.ClassBy(); c != ClassRead || by != "" || tl.ClassRecord().Floor != string(ClassRead) {
			t.Errorf("%s: %s by %q, recorded %+v; want a read", why, c, by, tl.ClassRecord())
		}
		for _, args := range []map[string]any{{"limit": 5}, {"created": map[string]any{"gte": 1}}, {"limit": 5, "expand": nil}} {
			if p, err := tl.params(args); err != nil || p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
				t.Errorf("%s, %v: %v %v, want no ask", why, args, p, err)
			}
		}
	}

	asks := func(why string, tl Tool, args map[string]any) {
		t.Helper()
		if c, _ := tl.CallClass(args); c.rank() < ClassIrreversible.rank() {
			t.Errorf("%s: %s", why, c)
		}
		if p, err := tl.params(args); err != nil || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s: %v %v, want each call asked", why, p, err)
		}
	}
	for why, args := range map[string]map[string]any{
		"a call that sends what the row holds":   {"expand": []any{"data.customer"}},
		"spelled as a form sends it":             {"expand[]": "data.customer"},
		"inside another":                         {"created": map[string]any{"expand": "x"}},
		"an argument its grant doesn't name":     {"starting_after": "x"},
		"the operation named again, another way": {"Stripe_Api_Operation_Id": "GetPages"},
	} {
		asks(why, look, args)
		if c, _ := look.CallClass(args); c != ClassMoney {
			t.Errorf("%s: %s, want money, as its name says it", why, c)
		}
	}
	for why, tl := range map[string]Tool{
		"spelled another way":                   narrowed("acme", "acme_api_read", "getPayments", inputs),
		"with a mark no eye sees":               narrowed("acme", "acme_api_read", "GetPayments\u200b", inputs),
		"its row says nothing of what it holds": narrowed("acme", "acme_api_read", "GetPaymentsAgain", inputs),
		"nobody read the named tool as a look":  narrowed("acme", "acme_api_read", "GetPages", inputs),
		"the taf may set what the row holds":    narrowed("acme", "acme_api_read", "GetPayments", inputs+`,"expand":{"type":"array","items":{"type":"string"}}`),
		"its grant fixes what the row holds": with(func(t *Tool) {
			t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"GetPayments","expand":["data.customer"]}`)
		}),
		"it takes arguments it doesn't name": with(func(t *Tool) {
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}}}`)
		}),
		"its inputs can't be read": with(func(t *Tool) { t.InputSchema = nil }),
		"off planque": with(func(t *Tool) {
			t.UpstreamURL, t.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
		}),
		"not marked read-only": with(func(t *Tool) { t.ReadOnly = false }),
		"marked destructive":   with(func(t *Tool) { t.DestructiveHint = true }),
		"its answer holds a key its row doesn't name": with(func(t *Tool) {
			t.OutputSchema = json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
		}),
	} {
		asks(why, tl, map[string]any{"limit": 5})
		if c, _ := tl.ClassBy(); c == ClassRead {
			t.Errorf("%s: the tool is a read", why)
		}
	}
	if c, _ := with(func(t *Tool) { t.Money = true }).ClassBy(); c != ClassMoney {
		t.Errorf("marked money: %s", c)
	}
	// Were its named tool's row to say a key, the key would hold it still.
	if !look.rowHolds(HandsOutCredential) || look.rowHolds(HandsOutLink) {
		t.Error("a narrowed look: a key's row must hold it, and a link's must not")
	}

	// A row that opens on none of the tools connected by it is said (rowsHeld): what was read isn't what's registered.
	held := rowsHeld{}
	held.count([]Tool{narrowed("acme", "acme_api_read", "GetPayments", inputs+`,"expand":{"type":"string"}`), narrowed("acme", "acme_api_read", "GetPages", inputs)})
	if got := held.nowhere(); len(got) != 1 || got[0] != "acme acme_api_read GetPayments" {
		t.Errorf("the rows that hold on none: %v", got)
	}
	held.count([]Tool{look})
	if got := held.nowhere(); len(got) != 0 {
		t.Errorf("one holds, and still said: %v", got)
	}
}

// Invariant: on Stripe's own page the payments, the invoices and the files are looked at with no question, as by its named
// tools, one payment once its Card opens it by who paid, and nothing else that hands out a way in is
// Category: money and sends
// Attack: "every evening, tell me which payments came in" asks each evening by one way of joining Stripe; or a page to pay at,
// a link to a file, a file's own contents or a secret that confirms a card is read unasked, or a payment's receipt comes back by
// expand
// Refused: these eight alone, on planque's grant, with expand neither fixed, settable nor sent
func TestStripesOwnPageLooksWhereItsNamedToolsDo(t *testing.T) {
	besidePlanque(t)
	const inputs = `"limit":{"type":"integer"},"starting_after":{"type":"string"}`
	looks := map[string]bool{"GetCharges": true, "GetChargesCharge": true, "GetChargesSearch": true, "GetInvoices": true, "GetInvoicesInvoice": true, "GetInvoicesSearch": true,
		"GetFiles": true, "GetFilesFile": true}
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	seen := 0
	for _, w := range twins["stripe"] {
		tl := narrowed("stripe", w.Tool, w.Operation, inputs)
		c, _ := tl.ClassBy()
		p, err := tl.params(map[string]any{"limit": 5})
		if err != nil {
			t.Fatal(err)
		}
		opened, _ := p[contract.ParamClassArgs].(map[string]string)
		if runs := (c == ClassRead || w.Operation == "GetChargesCharge" && opened[contract.ClassArgAbout] == contract.AboutPayer) && p[OwnerAskParam] == nil; runs != looks[w.Operation] {
			t.Errorf("%s: %s, asks %v; want it to run with no question: %v", w.Operation, c, p[OwnerAskParam], looks[w.Operation])
		}
		if !looks[w.Operation] {
			continue
		}
		seen++
		off, settable := tl, narrowed("stripe", w.Tool, w.Operation, inputs+`,"expand":{"type":"array","items":{"type":"string"}}`)
		off.UpstreamURL, off.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
		for why, call := range map[string]struct {
			tool Tool
			args map[string]any
		}{
			"sends expand":           {tl, map[string]any{"expand": []any{"data.latest_charge"}}},
			"the taf may set expand": {settable, map[string]any{"limit": 5}},
			"off planque":            {off, map[string]any{"limit": 5}},
		} {
			if p, err := call.tool.params(call.args); err != nil || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s, %s: %v %v, want each call asked", w.Operation, why, p, err)
			}
		}
	}
	if seen != len(looks) {
		t.Errorf("%d of the %d looks are in the table", seen, len(looks))
	}
	// By the connection service, the two that list payments run the same way.
	for _, name := range []string{"STRIPE_LIST_CHARGES", "STRIPE_SEARCH_CHARGES"} {
		tl := asPlanqueGrant(realTool{"stripe", name, "lists payments"}.managed())
		tl.ReadOnly = true
		if c, _ := tl.ClassBy(); c != ClassRead || tl.ownerAsk() != "" {
			t.Errorf("%s on planque's grant: %s, asks %q; want a read that runs", name, c, tl.ownerAsk())
		}
	}
}

// What the row holds is a plain argument's name, or the tables don't load.
func TestANarrowedLookHoldsPlainNames(t *testing.T) {
	for _, held := range []string{`""`, `"Expand"`, `"expand[]"`, `" expand"`} {
		err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "tools": [{"name": "ACME_LIST_PAYMENTS", "class": "irreversible", "kind": "hands_out", "hands_out": "link", "why": "A page."}],
			"pinned_twins": [{"tool": "acme_api_read", "operation": "GetPayments", "twin": "ACME_LIST_PAYMENTS", "held_arguments": [` + held + `], "why": "The same call."}]}`})
		if err == nil || !strings.Contains(err.Error(), "plain lower-case name") {
			t.Errorf("%s: %v, want the tables refused", held, err)
		}
	}
}
