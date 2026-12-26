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
			if p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyHandOver {
				t.Errorf("%s %v: asks %v, why %v; want each_call, %s", c.vendor, args, p[OwnerAskParam], p[EachCallWhyParam], EachCallWhyHandOver)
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

// Invariant: only a read's own mark says its links are handed over (kiff_each_call_why "hand_over")
// Category: authority
// Attack: a read KIFF holds for the shape of its answer, for a schema it can't read or by a reviewed row is approved, and a
// password reset in that answer goes through whole, to a person who connected nothing to hand over
// Refused: each says it hands out access, and never that it hands it over
func TestOnlyTheMarkHandsLinksOver(t *testing.T) {
	for name, tool := range map[string]Tool{
		"an answer's shape": {OutputSchema: []byte(`{"type":"object","properties":{"reset_url":{"type":"string"},"expires_at":{"type":"string"}}}`)},
		"an unread schema":  {OutputSchema: []byte(`[1,2]`)},
		"a reviewed row":    {App: "stripe", VendorTool: "STRIPE_RETRIEVE_CHARGE", UpstreamTool: "STRIPE_RETRIEVE_CHARGE"},
	} {
		tool.Name, tool.ReadOnly = "list_things", true
		p, err := tool.params(nil)
		if err != nil || p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyHandsOutRead {
			t.Errorf("%s: %v %v; want it held as one that hands out", name, p, err)
		}
	}
}
