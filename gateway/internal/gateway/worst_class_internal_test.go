package gateway

import "testing"

// Invariant: the class a tool is listed with (dev.kiff/class) is never lower than any one of its calls' class, so a runtime that keeps a run's calls by the listed class keeps every call that can't be undone.
// Category: authority
// Attack: a tool whose reviewed condition raises some calls (a draft that's sent) is listed by its lowest class, so the runtime sends the raised calls unkept
// Refused: WorstClass is the worst of the tool's class and its condition's, for every reviewed table entry with a condition
func TestAToolIsListedWithTheWorstClassAnyOfItsCallsTakes(t *testing.T) {
	for _, c := range []struct {
		tool Tool
		args []map[string]any
	}{
		{Tool{Name: "browse_act", UpstreamTool: "browse_act", App: "browser", Universal: true}, []map[string]any{
			{"steps": []any{map[string]any{"read": "r1", "submits": false}}},
			{"steps": []any{map[string]any{"press": "b1", "submits": true}}},
			{},
		}},
		{Tool{Name: "create_client_invoice_q1", UpstreamTool: "create_client_invoice", App: "qonto", Universal: true}, []map[string]any{
			{"status": "draft"}, {"status": "finalized"}, {},
		}},
	} {
		worst := c.tool.WorstClass()
		for _, a := range c.args {
			if got, _, _ := c.tool.CallClassBy(a); classRank[got] > classRank[worst] {
				t.Errorf("%s: listed %s, a call with %v is %s", c.tool.Name, worst, a, got)
			}
		}
		if worst != ClassIrreversible {
			t.Errorf("%s: listed %s", c.tool.Name, worst)
		}
	}
	// A condition that raises: the listing takes the raised class.
	tool := Tool{Name: "x", UpstreamTool: "x"}
	if tool.WorstClass() != tool.Class() {
		t.Errorf("a tool with no table entry is listed %s, its class %s", tool.WorstClass(), tool.Class())
	}
}
