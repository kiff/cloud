package gateway

import "testing"

// recordFill is a browse_act that types a value into a site's field and
// submits nothing, as the runtime marks it by the fill's ref.
func recordFill() map[string]any {
	no := false
	return steps(map[string]any{"fill": "f1", "value": "INV-2041", "label": "Order number", "submits": no})
}

func browserOpen(t *testing.T) Tool { return PlanqueTool(t, "browse_open", true) }

// Invariant: a browser call that carries a value from the person's records (a browse_act fill or a browse_open address the runtime marked records) asks its owner every call, as a hand-out does, whatever a Card counts; the person's own words, or no records mark, don't
// Category: authority
// Attack: a Card opens browse_act to run within a count, and a taf types a value read from the person's mail into a site, so the data leaves without their yes
// Refused: any records mark on a browse_act or browse_open call sends KIFF each_call with an irreversible class, on a run or not
func TestACallCarryingARecordAsksEveryCall(t *testing.T) {
	cases := map[string]struct {
		tool  Tool
		args  map[string]any
		marks map[string]string
	}{
		"a fill from the records":             {browserAct(), recordFill(), map[string]string{"f1": MarkRecords}},
		"a box search typed from the records": {browserAct(), boxSearch("INV-2041"), map[string]string{"f1": MarkRecords}},
		"one of two fills from the records": {browserAct(), steps(
			map[string]any{"fill": "f1", "value": "hp", "label": "Search", "submits": false},
			map[string]any{"fill": "f2", "value": "INV-2041", "label": "Order", "submits": false},
		), map[string]string{"f1": MarkRequest, "f2": MarkRecords}},
		"an address carrying a record": {browserOpen(t), map[string]any{"url": "https://shop.example/orders/INV-2041"}, map[string]string{"u": MarkRecords}},
	}
	for name, c := range cases {
		tl := c.tool
		tl.marks = c.marks
		p, err := tl.params(c.args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s: asks %v, want each_call", name, p[OwnerAskParam])
		}
		if p[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: class %v, want irreversible", name, p[ClassParam])
		}
	}
	// The person's own words, or no mark at all: no ask of its own (the
	// class still decides; a fill with no mark stays irreversible).
	for name, c := range map[string]struct {
		tool  Tool
		args  map[string]any
		marks map[string]string
	}{
		"a box search with the job's own words": {browserAct(), boxSearch("hp 305xl"), map[string]string{"f1": MarkRequest}},
		"a fill with no mark":                   {browserAct(), recordFill(), nil},
		"an address with no mark":               {browserOpen(t), map[string]any{"url": "https://shop.example/"}, nil},
	} {
		tl := c.tool
		tl.marks = c.marks
		p, err := tl.params(c.args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p[OwnerAskParam] != nil {
			t.Errorf("%s: asks %v, want no ask of its own", name, p[OwnerAskParam])
		}
	}
}

// Invariant: KIFF's served gate knows that some of a browser tool's calls carry data out: browse_act and each tool that opens a page record class_hands_out "some", so a Card that opens them is served gate asks (gate_why access) for those calls and its own gate for the rest
// Category: authority
// Attack: a Card's line says a page step goes ahead while a records fill through it asks, so the owner is told less than KIFF does
// Refused: browse_act and each tool that opens a page record "some", never "none"
func TestABrowserToolMaySendARecordOut(t *testing.T) {
	tools := []Tool{browserAct(), browserOpen(t)}
	for _, name := range browseWrites {
		tools = append(tools, PlanqueTool(t, name, false))
	}
	for _, tl := range tools {
		if got := tl.HandsOutCalls(); got != HandsOutSome {
			t.Errorf("%s: class_hands_out %q, want some", tl.UpstreamTool, got)
		}
	}
	// Any other planque tool: as before.
	if got := (Tool{Name: "notes", UpstreamTool: "update_note"}).HandsOutCalls(); got != HandsOutNone {
		t.Errorf("update_note: class_hands_out %q, want none", got)
	}
}
