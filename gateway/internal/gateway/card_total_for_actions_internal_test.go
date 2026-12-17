package gateway

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A total for some tools (a refund count of 3 a day) is said on those tools'
// lines only, never as every tool's budget: read on a lookup's line, "3 calls
// a day, shared by every tool this Card covers" told an agent its lookups
// stop at 3, and a count of 0 for refunds told it every call is held.
// Refused: a lookup's line naming the refund total; a refund's line calling
// it shared by every tool
func TestCardLineSaysATotalOnlyForTheToolsItCounts(t *testing.T) {
	refund, lookup := Tool{Name: "refund"}, Tool{Name: "lookup"}
	card := kiffapi.AgentCard{AgentID: "a", Cards: []kiffapi.Card{{ID: "mdt-x", OnExceed: "owner",
		Grants: []kiffapi.CardGrant{{Action: "refund"}, {Action: "lookup"}},
		Limits: []kiffapi.CardLimit{
			{Quantity: "count", Limit: 3, Window: "calendar_day", Remaining: 2, Used: 1, Status: "ok", Actions: []string{"refund"}},
			{Quantity: "count", Limit: 0, Window: "calendar_day", Status: "ok", Actions: []string{"Refund"}},
		}}}}
	r, l := cardLineWith(card, refund, true, nil), cardLineWith(card, lookup, true, nil)
	if strings.Contains(l, "each call asks") || strings.Contains(l, " 3 ") || strings.Contains(l, "2 left") {
		t.Errorf("the lookup's line says the refund's totals: %s", l)
	}
	if !strings.Contains(r, "each call asks the owner first") || strings.Contains(r, "every tool this Card covers") {
		t.Errorf("the refund's line: %s", r)
	}
}
