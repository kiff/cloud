package gateway

import "testing"

// Invariant: a call that asks every call says why to KIFF (kiff_each_call_why): "hands_out_read" for a read whose answer hands out access (a link or a credential), "hands_out" for one not declared a read, which words nothing, "records" for a browser call carrying a value from the person's records; any other call carries none, so the owner's hold says what it is, never that it moves money
// Category: words
// Attack: a held charge read is labelled "This moves money", or a records fill "every call of this tool", so the owner decides on a line that isn't true
// Refused: hands_out_read only on a read-only tool's call that hands out, hands_out on any other that does, records only on a records-marked browser call, nothing on any other
func TestACallThatAsksEveryCallSaysWhy(t *testing.T) {
	charge := Tool{Name: "stripe_charge", App: "stripe", UpstreamTool: "STRIPE_RETRIEVE_CHARGE", VendorTool: "STRIPE_RETRIEVE_CHARGE", ReadOnly: true}
	p, err := charge.params(map[string]any{"charge": "ch_1"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyHandsOutRead {
		t.Fatalf("a charge read: asks %v, why %v; want each_call, %s", p[OwnerAskParam], p[EachCallWhyParam], EachCallWhyHandsOutRead)
	}
	// The same row on a tool the owner didn't declare a read: it may do more than read, and the permit can't say which.
	notRead := charge
	notRead.ReadOnly = false
	if p, _ := notRead.params(map[string]any{"charge": "ch_1"}); p[EachCallWhyParam] != EachCallWhyHandsOut {
		t.Errorf("a tool not declared a read: why %v, want %s", p[EachCallWhyParam], EachCallWhyHandsOut)
	}
	// A read that hands nothing out.
	refunds := Tool{Name: "stripe_refunds", App: "stripe", UpstreamTool: "STRIPE_LIST_REFUNDS", VendorTool: "STRIPE_LIST_REFUNDS", ReadOnly: true}
	if p, _ := refunds.params(map[string]any{}); p[EachCallWhyParam] != nil {
		t.Errorf("a read that hands nothing out: why %v", p[EachCallWhyParam])
	}
	// A records fill, and a box search with the job's own words.
	act := browserAct()
	act.marks = map[string]string{"f1": MarkRecords}
	if p, _ := act.params(recordFill()); p[EachCallWhyParam] != EachCallWhyRecords {
		t.Errorf("a records fill: why %v, want %s", p[EachCallWhyParam], EachCallWhyRecords)
	}
	act.marks = map[string]string{"f1": MarkRequest}
	if p, _ := act.params(boxSearch("hp 305xl")); p[EachCallWhyParam] != nil {
		t.Errorf("a box search with the job's words: why %v", p[EachCallWhyParam])
	}
	// A sealed fill keeps its own code and says nothing more.
	act.marks = map[string]string{"f1": MarkRecords}
	sealed := steps(map[string]any{"fill": "f1", "saved": "card", "label": "Card", "submits": false})
	if p, _ := act.params(sealed); p[OwnerAskParam] != OwnerAskSealedFill || p[EachCallWhyParam] != nil {
		t.Errorf("a sealed fill: asks %v, why %v; want sealed_fill and none", p[OwnerAskParam], p[EachCallWhyParam])
	}
}

// Invariant: a page whose address carries a value from the person's records is irreversible for that value, by a code of its own, and
// nothing that was said of the tool speaks for the call
// Category: authority
// Attack: a page's opener that is irreversible already, on a server of somebody else's or before its connection's yes, keeps why it is,
// and its person's word on the tool lets the value go
// Refused: no digest is sent, and no code for the tool's own class
func TestAnAddressThatCarriesARecordSaysSo(t *testing.T) {
	ours := PlanqueTool(t, "browse_open", false)
	ours.ReviewedEffect = true
	waits, elsewhere := PlanqueTool(t, "browse_open", false), PlanqueTool(t, "browse_open", false)
	elsewhere.UpstreamURL, elsewhere.Audience = "https://tools.example/mcp/acc_1/grt_1", "https://tools.example/mcp/acc_1/grt_1"
	cases := map[string]struct {
		tool Tool
		by   any
	}{"approved": {ours, ClassByRecord}, "before its connection's yes": {waits, nil}, "on another server": {elsewhere, nil}}
	for _, name := range browseWrites { // each tool that's given an address, and not the open alone
		each := cases["approved"]
		each.tool = PlanqueTool(t, name, false)
		each.tool.ReviewedEffect = true
		cases[name] = each
	}
	// And one of the browser's that KIFF has no name for: by what it carries, it asks.
	unnamed := PlanqueTool(t, "browse_open", false)
	unnamed.UpstreamTool, unnamed.VendorTool = "browse_newest", "browse_newest"
	cases["one that's on no list"] = struct {
		tool Tool
		by   any
	}{unnamed, nil}
	for name, c := range cases {
		c.tool.marks = map[string]string{"query:order": MarkRecords}
		p, err := c.tool.params(map[string]any{"url": "https://shop.example/?order=ZK-48213"})
		if err != nil {
			t.Fatal(err)
		}
		if p[ClassParam] != string(ClassIrreversible) || p[ClassByParam] != c.by || p[SaidOfParam] != nil || p[OwnerAskParam] != OwnerAskEachCall || p[EachCallWhyParam] != EachCallWhyRecords {
			t.Errorf("%s: %v by %v, said of %v, asks %v, why %v", name, p[ClassParam], p[ClassByParam], p[SaidOfParam], p[OwnerAskParam], p[EachCallWhyParam])
		}
		c.tool.marks = map[string]string{"query:order": MarkRequest}
		if p, _ := c.tool.params(map[string]any{"url": "https://shop.example/?order=ZK-48213"}); p[ClassByParam] == ClassByRecord || p[EachCallWhyParam] != nil {
			t.Errorf("%s, with the person's own words: by %v, why %v", name, p[ClassByParam], p[EachCallWhyParam])
		}
	}
}
