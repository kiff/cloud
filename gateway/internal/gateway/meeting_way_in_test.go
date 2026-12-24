package gateway

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Invariant: a look runs with its whole answer's format known where its row names every way in, and any other key still holds
// Category: authority
// Attack: a meeting's password in the format reads as a key, so a week's meetings ask each time and their Card says they write;
// or, opened too wide, an account's password passes as a meeting's, or an answer that comes whole runs unasked
// Refused: only the fields the tool's own reviewed row names, where it names them, on a look, at the relay that cuts by that row
func TestALookRunsWhereItsRowNamesEveryWayIn(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	// The answer of GOOGLECALENDAR_EVENTS_LIST as its vendor publishes it, without its descriptions.
	raw, err := os.ReadFile("testdata/google-events-list-answer.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"password"`) {
		t.Fatal("the format has no password: this test proves nothing")
	}
	// An invoice by Stripe's reference: its own secret, and the one of a payment in its last error.
	const invoice = `{"type":"object","properties":{"data":{"type":"array","items":{"type":"object","properties":{"hosted_invoice_url":{"type":"string"},
		"confirmation_secret":{"type":"object","properties":{"client_secret":{"type":"string"}}},
		"last_finalization_error":{"type":"object","properties":{"payment_intent":{"type":"object","properties":{"client_secret":{"type":"string"}}}}}}}}}}`
	on := func(app, name, answer string) Tool {
		u := testPlanque + "/mcp/t1/grt_1"
		return Tool{Name: "look", VendorTool: name, VendorArgs: true, App: app, ReadOnly: true, Mode: ModeRelay, UpstreamURL: u, Audience: u,
			OutputSchema: json.RawMessage(answer)}
	}
	looks := map[string]Tool{}
	for app, prefix := range calendarApps {
		for _, n := range calendarEventReads {
			looks[prefix+n] = on(app, prefix+n, string(raw))
		}
	}
	for _, n := range []string{"STRIPE_LIST_INVOICES", "STRIPE_SEARCH_INVOICES", "STRIPE_GET_INVOICES_INVOICE"} {
		looks[n] = on("stripe", n, invoice)
	}
	for name, tl := range looks {
		// A Stripe call that asks for a stored secret's own value still asks: the app's rule on what a call sends.
		hands := HandsOutNone
		if tl.App == "stripe" {
			hands = HandsOutSome
			if p, err := tl.params(map[string]any{"expand": []any{"payload"}}); err != nil || p[OwnerAskParam] == nil {
				t.Errorf("%s, asked for a secret's value: %v %v, want an ask", name, p, err)
			}
		}
		if r := tl.ClassRecord(); r.Class != string(ClassRead) || r.HandsOut != hands || r.Floor != string(ClassRead) {
			t.Errorf("%s, as its Card reads it: %+v, want a read that hands out on %s of its calls", name, r, hands)
		}
		if p, err := tl.params(map[string]any{"id": "1"}); err != nil || p[OwnerAskParam] != nil {
			t.Errorf("%s, a call: %v %v, want no ask", name, p, err)
		}
		// As the relay asks before it connects it, by which it marks the tool a read.
		asked := ClassifyTool{VendorTool: name, App: tl.App, ReadOnlyHint: true, OutputSchema: tl.OutputSchema}
		if r := asked.tool().ClassRecord(); r.Class != string(ClassRead) || r.Floor != string(ClassRead) {
			t.Errorf("%s, asked before it's connected: %+v, want a read", name, r)
		}
	}
	const secret, points = `{"type":"object","properties":{"password":{"type":"string"}}}`, `{"type":"array","items":{"$ref":"#/$defs/X"}}`
	calendar := func(answer string) Tool { return on("googlecalendar", "GOOGLECALENDAR_EVENTS_LIST", answer) }
	off := calendar(string(raw))
	off.UpstreamURL, off.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
	for why, tl := range map[string]Tool{
		"whole, off the relay":                    off,
		"an account's password":                   calendar(secret),
		"beside the entry points":                 calendar(`{"type":"object","properties":{"entryPoints":` + points + `,"password":{"type":"string"}},"$defs":{"X":{"type":"object"}}}`),
		"one schema, in an entry point and out":   calendar(`{"type":"object","properties":{"entryPoints":` + points + `,"owner":{"$ref":"#/$defs/X"}},"$defs":{"X":` + secret + `}}`),
		"one schema, out and in an entry point":   calendar(`{"type":"object","properties":{"creator":{"$ref":"#/$defs/X"},"entryPoints":` + points + `},"$defs":{"X":` + secret + `}}`),
		"another key in an entry point":           calendar(`{"type":"object","properties":{"entryPoints":{"type":"array","items":{"type":"object","properties":{"access_token":{"type":"string"}}}}}}`),
		"another app's field on this one":         calendar(invoice),
		"an invoice's answer with a second key":   on("stripe", "STRIPE_LIST_INVOICES", `{"type":"object","properties":{"client_secret":{"type":"string"},"api_key":{"type":"string"}}}`),
		"a tool whose row doesn't name the field": on("stripe", "STRIPE_LIST_FILES", invoice),
		"a tool whose job is the secret":          on("stripe", "STRIPE_CREATE_PAYMENT_INTENT", invoice),
	} {
		if r := tl.ClassRecord(); r.Class == string(ClassRead) {
			t.Errorf("%s: %+v, want it held", why, r)
		}
		if p, err := tl.params(map[string]any{"id": "1"}); err != nil || p[OwnerAskParam] == nil && tl.VendorTool != "STRIPE_CREATE_PAYMENT_INTENT" {
			t.Errorf("%s: %v %v, want an ask", why, p, err)
		}
	}
}

// Invariant: KIFF opens a look only for what the relay leaves out of its answer
// Category: authority, and one contract read on both sides
// Attack: KIFF reads the format, the relay each answer, and a password goes through in the shape only one of them knew
// Refused: one file of cases (testdata/ways-in.json) that the relay's tests read too
func TestALookRunsByTheCasesTheRelayCuts(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	raw, err := os.ReadFile("testdata/ways-in.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			Name, App, Tool string
			Format, Answer  json.RawMessage
			Gone            []string
			Runs            bool
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil || len(f.Cases) == 0 {
		t.Fatalf("the cases: %v", err)
	}
	for _, c := range f.Cases {
		for _, way := range c.Gone {
			if !strings.Contains(string(c.Answer), way) {
				t.Errorf("%s: the answer doesn't hold %q, so the case proves nothing", c.Name, way)
			}
		}
		u := testPlanque + "/mcp/t1/grt_1"
		tl := Tool{Name: "look", VendorTool: c.Tool, VendorArgs: true, App: c.App, ReadOnly: true, Mode: ModeRelay, UpstreamURL: u, Audience: u, OutputSchema: c.Format}
		if got := tl.ClassRecord().Class == string(ClassRead); got != c.Runs {
			t.Errorf("%s: runs %v, want %v", c.Name, got, c.Runs)
		}
	}
}
