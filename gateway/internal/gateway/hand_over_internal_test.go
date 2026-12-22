package gateway

import (
	"strings"
	"testing"
)

// Invariant: a read connected to hand its links over (hand_over) asks on every call and is never taken for the look beside it
// Category: authority
// Attack: the same reviewed read, connected a second time to answer with its links, runs free as the look does; it's run in a
// practice; Coach's setup reads get it; a Card signs it as a lower class than it is; a call's own argument takes the mark away
// Refused: it's irreversible at its floor too, each call asks as one that hands out a link, and a practice never runs it
func TestAReadThatHandsItsLinksOverIsNeverTheLook(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	grant := testPlanque + "/mcp/acct/grt_1"
	for _, c := range []struct{ app, vendor string }{{"gmail", "GMAIL_FETCH_EMAILS"}, {"outlook", "OUTLOOK_LIST_EVENTS"}, {"acme", "ACME_LIST_CONTACTS"}} {
		look := Tool{Name: "x", App: c.app, VendorTool: c.vendor, UpstreamTool: c.vendor, ReadOnly: true, UpstreamURL: grant, Audience: grant, Mode: ModeRelay,
			InputSchema: []byte(`{"type":"object","properties":{"id":{"type":"string"}}}`)}
		if p, err := look.params(map[string]any{"id": "1"}); err != nil || p[ClassParam] != string(ClassRead) || p[OwnerAskParam] != nil {
			t.Fatalf("%s: the look itself: %v %v", c.vendor, p, err)
		}
		over := look
		over.HandOver, over.ReadOnly = true, false
		for _, args := range []map[string]any{{"id": "1"}, {"id": "1", "hand_over": false}} {
			p, err := over.params(args)
			if err != nil {
				t.Fatal(err)
			}
			if p[ClassParam] != string(ClassIrreversible) || p[ClassFloorParam] != string(ClassIrreversible) {
				t.Errorf("%s %v: class %v, floor %v; want irreversible for both", c.vendor, args, p[ClassParam], p[ClassFloorParam])
			}
			if p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyHandsOutRead || p[HandsOverParam] != true {
				t.Errorf("%s %v: asks %v, why %v; want each_call, %s", c.vendor, args, p[OwnerAskParam], p[EachCallWhyParam], EachCallWhyHandsOutRead)
			}
			if over.surelyReads(p) {
				t.Errorf("%s: a practice runs it", c.vendor)
			}
		}
		if c, err := Contract([]Tool{look, over}); err != nil || strings.Count(c, "risk: low") != 1 {
			t.Errorf("%s: the setup reader's contract: %v\n%s", c, err, c)
		}
		if r := over.ClassRecord(); r.Class != string(ClassIrreversible) || r.Floor != string(ClassIrreversible) || r.HandsOut != HandsOutEvery || r.Known {
			t.Errorf("%s: its record is %+v", c.vendor, r)
		}
	}
	// A send marked so is never said to be a read.
	send := Tool{Name: "x", App: "gmail", VendorTool: "GMAIL_SEND_EMAIL", UpstreamTool: "GMAIL_SEND_EMAIL", HandOver: true, UpstreamURL: grant, Audience: grant, Mode: ModeRelay}
	if p, err := send.params(nil); err != nil || p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyHandsOut || p[ClassParam] != string(ClassIrreversible) {
		t.Errorf("a send marked as one: %v %v", p, err)
	}
}

// Invariant: a call says it hands access over (kiff_hands_over) only by its connection's mark or a reviewed row
// Category: authority
// Attack: a read KIFF holds for the shape of its answer alone is approved, and a password reset in that answer goes through whole
// Refused: the shape holds the call, and never says it hands over; a reviewed row does, and so does what a call asks for by one
func TestOnlyAMarkOrAReviewedRowSaysACallHandsOver(t *testing.T) {
	link := []byte(`{"type":"object","properties":{"download_url":{"type":"string"}}}`)
	for name, c := range map[string]struct {
		tool Tool
		args map[string]any
		over bool
	}{
		"an answer's shape alone":                   {Tool{Name: "x", App: "acme", VendorTool: "ACME_LIST_FILES", UpstreamTool: "ACME_LIST_FILES", ReadOnly: true, OutputSchema: link}, nil, false},
		"a reviewed row":                            {Tool{Name: "x", App: "stripe", VendorTool: "STRIPE_RETRIEVE_CHARGE", UpstreamTool: "STRIPE_RETRIEVE_CHARGE", ReadOnly: true}, map[string]any{"charge": "ch_1"}, true},
		"the row's name on the vendor's own server": {Tool{Name: "x", VendorTool: "STRIPE_RETRIEVE_CHARGE", UpstreamTool: "STRIPE_RETRIEVE_CHARGE", ReadOnly: true, UpstreamURL: "https://mcp.stripe.com/"}, map[string]any{"charge": "ch_1"}, false},
	} {
		p, err := c.tool.params(c.args)
		if err != nil || p[OwnerAskParam] != OwnerAskEachCall {
			t.Fatalf("%s isn't held: %v %v", name, p, err)
		}
		if got := p[HandsOverParam] == true; got != c.over {
			t.Errorf("%s: hands over %v, want %v", name, got, c.over)
		}
	}
}
