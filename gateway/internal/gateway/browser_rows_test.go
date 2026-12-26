package gateway

import (
	"slices"
	"testing"
)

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
		// A call of it runs by itself only once its connection's yes put the profile in force: until then it asks.
		waits := Tool{Name: name + "_tjog", UpstreamTool: name, VendorTool: name, App: "browser", Mode: ModeRelay}
		page := map[string]any{"url": "https://shop.example/pens"}
		if c, _, by := waits.CallClassBy(page); c != ClassIrreversible || by != ClassByUnproved {
			t.Errorf("a call of %s while its connection waits: %s (%q)", name, c, by)
		}
		waits.ReviewedEffect = true
		if c, _, by := waits.CallClassBy(page); c != ClassWrite || by != "" {
			t.Errorf("a call of %s once it's approved: %s (%q)", name, c, by)
		}
		// The same name on a server that isn't planque's browser: the gateway keeps no app for it.
		own := Tool{Name: name, UpstreamTool: name}
		if c, by := own.ClassBy(); c != ClassIrreversible || by != ClassByUnproved || own.known() {
			t.Errorf("%s of nobody's review: %s (%q), known %v", name, c, by, own.known())
		}
	}
	// Every tool in the code that opens a page has its row, and no other write has one.
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	for name, row := range tables["browser"] {
		if row.class == ClassWrite && !slices.Contains(browseWrites, name) {
			t.Errorf("%s has a write's row and isn't among the page tools", name)
		}
	}
	if len(tables["browser"]) != len(browseWrites)+1 {
		t.Errorf("%d rows for %d page tools and browse_act", len(tables["browser"]), len(browseWrites))
	}
	// What acts and what pays keep their own. A click that submits nothing goes as a write, counted and not asked, and it waits for
	// its connection's yes as the others do. What a Card says of it is the same before and after.
	act := Tool{Name: "browse_act", UpstreamTool: "browse_act", VendorTool: "browse_act", App: "browser", Mode: ModeRelay}
	click := map[string]any{"url": "https://shop.example/pens", "steps": []any{map[string]any{"click": "e4", "label": "Blue", "submits": false}}}
	if c, _, by := act.CallClassBy(click); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("a click while its connection waits: %s (%q)", c, by)
	}
	before, beforeBy := act.ClassBy()
	act.ReviewedEffect = true
	if c, _, by := act.CallClassBy(click); c != ClassWrite || by != "" {
		t.Errorf("a click once it's approved: %s (%q)", c, by)
	}
	if after, by := act.ClassBy(); before != ClassIrreversible || after != before || by != beforeBy {
		t.Errorf("browse_act on a Card: %s (%q) before, %s (%q) after", before, beforeBy, after, by)
	}
	pay := Tool{Name: "browse_pay", UpstreamTool: "browse_pay", VendorTool: "browse_pay", App: "browser"}
	if c := pay.Class(); c != ClassMoney {
		t.Errorf("browse_pay: %s", c)
	}
}
