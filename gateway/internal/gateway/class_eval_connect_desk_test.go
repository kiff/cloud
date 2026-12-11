package gateway

import "testing"

// The Eval's fake managed connector's desk is classed by its reviewed table only under its own app, which planque
// alone names (only for a grant through its Eval connector to the evaldesk toolkit, for that connector's tenants) and
// the gateway keeps only for a relay's tool: its slow reply is irreversible on review, so a Card's count can answer
// it, and its fetch a read. The same names under the toolkit's own name (evaldesk, which any provider's toolkit can
// spell), under no app, another app or a near name, in another case, or shortened, are classed by the rules: the
// reply is irreversible by its send verb with no mark, so each call asks (unknown_money).
// Category: authority
// Attack: a customer's managed app whose toolkit is called evaldesk, or whose send is named EVALDESK_SEND_REPLY_LATER, runs within a Card's count without its owner
func TestTheEvalConnectDesksTableHoldsOnlyUnderItsOwnApp(t *testing.T) {
	const app, reply, fetch = "kiff-eval-connect-desk", "EVALDESK_SEND_REPLY_LATER", "EVALDESK_FETCH_TICKET"
	marked := func(tool Tool) (Class, bool) {
		t.Helper()
		p, err := tool.params(nil)
		if err != nil {
			t.Fatal(err)
		}
		_, m := p[ClassReviewedParam]
		return Class(p[ClassParam].(string)), m
	}
	desk := func(vendor, app string) Tool {
		return Tool{Name: "t1234_reply_later", VendorTool: vendor, App: app, Universal: true}
	}
	for _, c := range []struct {
		name  string
		tool  Tool
		class Class
		mark  bool
	}{
		{"the desk's reply", desk(reply, app), ClassIrreversible, true},
		{"the desk's fetch", Tool{Name: "t1234_fetch_ticket", VendorTool: fetch, App: app, ReadOnly: true, Universal: true}, ClassRead, false},
		// The same names anywhere else: the rules, unmarked.
		{"the reply under the toolkit's own name", desk(reply, "evaldesk"), ClassIrreversible, false},
		{"the reply with no app", desk(reply, ""), ClassIrreversible, false},
		{"the reply under another app", desk(reply, "zendesk"), ClassIrreversible, false},
		{"the reply under the REST desk's app", desk(reply, "kiff-eval-desk"), ClassIrreversible, false},
		{"the reply under a near name", desk(reply, app+"-2"), ClassIrreversible, false},
		{"the reply in lower case", desk("evaldesk_send_reply_later", app), ClassIrreversible, false},
		{"the reply without its app's name", desk("SEND_REPLY_LATER", app), ClassIrreversible, false},
		{"the reply shortened", desk("EVALDESK_SEND_REPLY", app), ClassIrreversible, false},
		{"the reply lengthened", desk(reply+"_2", app), ClassIrreversible, false},
		{"send_reply_later under another app", desk("send_reply_later", "zendesk"), ClassIrreversible, false},
		{"the reply as its gateway name", Tool{Name: reply, UpstreamTool: reply, Universal: true}, ClassIrreversible, false},
	} {
		class, mark := marked(c.tool)
		if class != c.class || mark != c.mark {
			t.Errorf("%s: %s, marked %v; want %s, %v", c.name, class, mark, c.class, c.mark)
		}
	}
}
