package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: a Card says that a step goes ahead inside its count only where KIFF lets the count answer the step's calls
// Category: honesty
// Attack: "Create the discount: goes ahead, 1 call in total, then it asks" is signed, and its first call asks
// Refused: the gateway's own answer decides, whatever else is known of the tool; and of two tools by one name, the stricter's
func TestACardSaysGoesAheadOnlyOfWhatACountAnswers(t *testing.T) {
	grant := mandate.Grant{Action: "create_coupon", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}
	card := mandate.Mandate{ID: "card-1", Subject: "agent", Domain: "gateway", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{grant},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 1, Window: mandate.WindowLifetime}}}
	tool := func(byItself string, known bool) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: known, ByItself: byItself, HandsOutRead: true}
	}
	for name, c := range map[string]struct {
		tool tooloutcome.ToolClass
		want string
	}{
		"known by its vendor's mark, and never by itself": {tool(contract.ByItselfNever, true), gateAsks},
		"reviewed":                      {tool(contract.ByItselfWithinCount, true), gateLimits},
		"a write that no review proves": {tool(contract.ByItselfWithinCount, false), gateLimits},
		"not said yet, and known":       {tool("", true), gateLimits},
		"not said yet, and not known":   {tool("", false), gateAsks},
	} {
		if got := gateOf(card, grant, c.tool).gate; got != c.want {
			t.Errorf("%s: the Card says %q, want %q", name, got, c.want)
		}
	}
	// Two stored tools whose names differ in case alone: a call may meet either.
	two := map[string]tooloutcome.ToolClass{"create_coupon": tool(contract.ByItselfWithinCount, true), "CREATE_COUPON": tool(contract.ByItselfNever, true)}
	if tc, _ := toolClassOf(two, "create_coupon"); tc.ByItself != contract.ByItselfNever {
		t.Errorf("two by one name: %q", tc.ByItself)
	}
	two["CREATE_COUPON"] = tool("", true)
	if tc, _ := toolClassOf(two, "create_coupon"); tc.ByItself != "" {
		t.Errorf("one of two not said yet: %q", tc.ByItself)
	}
}
