package gateway

import "testing"

// Invariant: a page tool of planque's browser is what KIFF's own row says, whether or not its connection has been approved, and
// its name proves nothing by itself
// Category: authority
// Attack: a Card is drafted while the browser waits for its yes, reads its page tools as nobody's, and asks at each page of a
// purchase that its owner said may go by itself; or somebody's own server lists a tool under the same name, to run as reviewed
func TestAPageToolIsWhatItsRowSaysBeforeAndAfterItsYes(t *testing.T) {
	for _, name := range browseWrites {
		for _, approved := range []bool{false, true} {
			tool := Tool{Name: name + "_tjog", UpstreamTool: name, VendorTool: name, App: "browser", Mode: ModeRelay, ReviewedEffect: approved}
			c, by := tool.ClassBy()
			if c != ClassWrite || by != "" || !tool.known() || tool.unproved() || tool.ownerAsk() != "" {
				t.Errorf("%s, approved %v: %s (%q), known %v, unproved %v, asks %q", name, approved, c, by, tool.known(), tool.unproved(), tool.ownerAsk())
			}
		}
		// The same name on a server that isn't planque's browser: the gateway keeps no app for it.
		own := Tool{Name: name, UpstreamTool: name}
		if c, by := own.ClassBy(); c != ClassIrreversible || by != ClassByUnproved || own.known() {
			t.Errorf("%s of nobody's review: %s (%q), known %v", name, c, by, own.known())
		}
	}
	// What acts and what pays keep their own.
	act := Tool{Name: "browse_act", UpstreamTool: "browse_act", VendorTool: "browse_act", App: "browser"}
	if c := act.Class(); c != ClassIrreversible {
		t.Errorf("browse_act: %s", c)
	}
	pay := Tool{Name: "browse_pay", UpstreamTool: "browse_pay", VendorTool: "browse_pay", App: "browser"}
	if c := pay.Class(); c != ClassMoney {
		t.Errorf("browse_pay: %s", c)
	}
}
