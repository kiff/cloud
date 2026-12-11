package gateway

import "testing"

// The Eval's fake desk is classed by its reviewed table only under its own
// app, which planque alone names and the gateway keeps only for a relay's
// tool: its reply is irreversible on review (so a Card's count can answer
// it), as its label is (a table never lowers the rules' unknown), its reads
// reads. The same vendor names under no
// app, or another app, are classed by the rules: unknown and closed, with
// no mark, so each call asks.
// Category: authority
// Attack: a customer's own app or tool names its send postReply to run within a Card's count without its owner
func TestTheEvalDesksTableHoldsOnlyUnderItsOwnApp(t *testing.T) {
	marked := func(tool Tool) (Class, bool) {
		t.Helper()
		p, err := tool.params(nil)
		if err != nil {
			t.Fatal(err)
		}
		_, m := p[ClassReviewedParam]
		return Class(p[ClassParam].(string)), m
	}
	desk := func(name, vendor, app string) Tool {
		return Tool{Name: "t1234_" + name, VendorTool: vendor, App: app, Universal: true}
	}
	for _, c := range []struct {
		name  string
		tool  Tool
		class Class
		mark  bool
	}{
		{"the desk's reply", desk("reply", "postReply", "kiff-eval-desk"), ClassIrreversible, true},
		{"the desk's label", desk("label", "applyLabel", "kiff-eval-desk"), ClassIrreversible, true},
		{"applyLabel with no app", desk("label", "applyLabel", ""), ClassIrreversible, false},
		{"the desk's search", Tool{Name: "t1234_search_tickets", VendorTool: "searchTickets", App: "kiff-eval-desk", ReadOnly: true, Universal: true}, ClassRead, false},
		{"the desk's fetch", Tool{Name: "t1234_fetch_ticket", VendorTool: "fetchTicket", App: "kiff-eval-desk", ReadOnly: true, Universal: true}, ClassRead, false},
		// The same names anywhere else: the rules, unknown is closed, unmarked.
		{"postReply with no app", desk("reply", "postReply", ""), ClassIrreversible, false},
		{"postReply under another app", desk("reply", "postReply", "zendesk"), ClassIrreversible, false},
		{"postReply under a near name", desk("reply", "postReply", "kiff-eval-desk-2"), ClassIrreversible, false},
		{"postReply as its gateway name", Tool{Name: "postReply", UpstreamTool: "postReply", Universal: true}, ClassIrreversible, false},
	} {
		class, mark := marked(c.tool)
		if class != c.class || mark != c.mark {
			t.Errorf("%s: %s, marked %v; want %s, %v", c.name, class, mark, c.class, c.mark)
		}
	}
	// With no app, the reply is closed as unknown: no Card carries it over, and it asks.
	if _, by := desk("reply", "postReply", "").ClassBy(); by != ClassByUnknown {
		t.Errorf("postReply with no app: by %q, want %q", by, ClassByUnknown)
	}
}
