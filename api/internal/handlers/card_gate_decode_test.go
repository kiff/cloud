package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: the gate is read from the Card decoded once, by the predicates KIFF decides with; a Card whose terms KIFF can't read is served unknown on every grant, never a softer line
// Category: authority
// Attack: a total or a per-call cap KIFF can't read is skipped, so a grant reads "within the Card's limits" or "open" on terms nobody can check
// Refused: a quantity that doesn't parse leaves the whole Card undecoded, and each grant's gate is unknown
func TestACardKIFFCantReadIsServedUnknown(t *testing.T) {
	classes := map[string]tooloutcome.ToolClass{
		"delete_draft": {Class: "delete", Known: true, HandsOutRead: true},
		"refund":       {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
	}
	for name, aggs := range map[string][]any{
		"a total KIFF can't read": {map[string]any{"quantity": "sum", "limit": float64(500), "window": "calendar_day"}},
		"a count spelled wrong":   {map[string]any{"quantity": "calls", "limit": float64(5), "window": "calendar_day"}},
	} {
		card := map[string]any{"domain": "gateway", "aggregates": aggs, "grants": []any{
			map[string]any{"action": "delete_draft", "opens": []any{map[string]any{"class": "delete"}}},
			map[string]any{"action": "refund", "opens": []any{map[string]any{"class": "money", "within": true}},
				"per_action_max": []any{map[string]any{"quantity": "sum(amount_cents)", "max": float64(500)}}},
		}}
		withKindFloors(card, classes)
		for _, g := range jsonObjects(card["grants"]) {
			if g["gate"] != gateUnknown {
				t.Errorf("%s, %s: gate %v, want unknown", name, g["action"], g["gate"])
			}
		}
	}
	// The same Card with terms KIFF reads is served as decided.
	card := map[string]any{"domain": "gateway", "aggregates": []any{map[string]any{"quantity": "count", "limit": float64(5), "window": "calendar_day"}},
		"grants": []any{map[string]any{"action": "delete_draft", "opens": []any{map[string]any{"class": "delete"}}}}}
	withKindFloors(card, classes)
	if g := jsonObjects(card["grants"])[0]; g["gate"] != gateLimits {
		t.Errorf("a Card KIFF reads: gate %v, want limits", g["gate"])
	}
}
