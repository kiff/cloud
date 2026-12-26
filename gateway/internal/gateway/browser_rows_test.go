package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a page tool of planque's browser is what KIFF's own row says, whether or not its connection has been approved, and
// its name proves nothing by itself
// Category: authority
// Attack: a Card is drafted while the browser waits for its yes, reads its page tools as nobody's, and asks at each page of a
// purchase that its owner said may go by itself; or somebody's own server lists a tool under the same name, to run as reviewed
func TestAPageToolIsWhatItsRowSaysBeforeAndAfterItsYes(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	cases, err := contract.Vectors()
	if err != nil {
		t.Fatal(err)
	}
	// Each as planque registers it, from the cases both sides hold: under no app, on one of its grants.
	registered := func(name string) Tool {
		t.Helper()
		at := slices.IndexFunc(cases, func(v contract.Vector) bool { return v.ID == name })
		if at < 0 {
			t.Fatalf("the contract has no case of %s", name)
		}
		var r contract.Registration
		if err := json.Unmarshal(cases[at].Request, &r); err != nil {
			t.Fatal(err)
		}
		if r.App != "" {
			t.Fatalf("%s is registered under %q now: this test and opensPages rest on none", name, r.App)
		}
		on := testPlanque + "/mcp/acc_1/grt_1"
		return Tool{Name: r.Name, UpstreamTool: r.Tool, VendorTool: r.VendorTool, App: r.App, ReadOnly: r.ReadOnly, Mode: r.Mode, UpstreamURL: on, Audience: on}
	}
	for _, name := range browseWrites {
		underItsApp := Tool{Name: name + "_tjog", UpstreamTool: name, VendorTool: name, App: "browser", Mode: ModeRelay}
		for _, tool := range []Tool{registered(name), underItsApp} {
			for _, approved := range []bool{false, true} {
				tool.ReviewedEffect = approved
				c, by := tool.ClassBy()
				if c != ClassWrite || by != "" || !tool.known() || tool.unproved() || tool.ownerAsk() != "" {
					t.Errorf("%s, app %q, approved %v: %s (%q), known %v, unproved %v, asks %q", name, tool.App, approved, c, by, tool.known(), tool.unproved(), tool.ownerAsk())
				}
				// A call of it runs by itself only once its connection's yes put the profile in force: until then it asks.
				want, why := ClassIrreversible, ClassByUnproved
				if approved {
					want, why = ClassWrite, ""
				}
				if c, _, by := tool.CallClassBy(map[string]any{"url": "https://shop.example/pens"}); c != want || by != why {
					t.Errorf("a call of %s, app %q, approved %v: %s (%q)", name, tool.App, approved, c, by)
				}
			}
		}
		// The same name on a server that isn't planque's, or on its host but not relayed to a grant.
		elsewhere := registered(name)
		elsewhere.UpstreamURL, elsewhere.Audience = "https://tools.example/mcp/acc_1/grt_1", "https://tools.example/mcp/acc_1/grt_1"
		verify := registered(name)
		verify.Mode = ModeVerify
		for where, own := range map[string]Tool{"on another server": elsewhere, "not relayed": verify} {
			if c, by := own.ClassBy(); c != ClassIrreversible || by != ClassByUnproved || own.known() {
				t.Errorf("%s %s: %s (%q), known %v", name, where, c, by, own.known())
			}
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
	// What acts and what pays keep their own class, as they're registered.
	for name, want := range map[string]Class{"browse_act": ClassIrreversible, "browse_pay": ClassMoney} {
		if c := registered(name).Class(); c != want {
			t.Errorf("%s: %s, want %s", name, c, want)
		}
	}
}
