package handlers

import "testing"

// A Card in force shows each grant's gate and class from its own shown grant,
// matched by action, never by place alone: with the shown grants in another
// order, a refund that asks must never read a lookup's "within limits", nor a
// lookup the refund's money class.
// Refused: another tool's gate or class on a grant
func TestACardInForceShowsEachGrantItsOwnGateWhateverTheOrder(t *testing.T) {
	gs := []map[string]any{{"action": "list_payments"}, {"action": "refund"}, {"action": "list_refunds"}}
	shown := []map[string]any{
		{"action": "refund", "gate": "asks", "tool_class": "money"},
		{"action": "list_payments", "gate": "within_limits", "tool_class": "read"},
		{"action": "other_tool", "gate": "closed", "tool_class": "delete"},
	}
	withShownGrants(gs, shown)
	if gs[0]["gate"] != "within_limits" || gs[0]["tool_class"] != "read" {
		t.Errorf("the lookup shows another grant's fields: %v", gs[0])
	}
	if gs[1]["gate"] != "asks" || gs[1]["tool_class"] != "money" {
		t.Errorf("the refund shows another grant's fields: %v", gs[1])
	}
	if _, ok := gs[2]["gate"]; ok {
		t.Errorf("a grant with no shown grant of its action shows one: %v", gs[2])
	}
	// The same action twice keeps its own place.
	two := []map[string]any{{"action": "refund"}, {"action": "refund"}}
	withShownGrants(two, []map[string]any{{"action": "refund", "gate": "asks"}, {"action": "refund", "gate": "closed"}})
	if two[0]["gate"] != "asks" || two[1]["gate"] != "closed" {
		t.Errorf("one action twice: %v", two)
	}
}
