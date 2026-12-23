package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a phone number is claimed without asking only once, the one its Card names, within the month's credits, and never given back without asking
// Category: money
// Attack: the claim runs again, for another number, for more credits, or on a Card whose one call is counted per number; a Card is drafted so that giving a number back runs by itself; or a Card opens the claim and the release is tried under it
// Refused: each is held for the owner or outside the Card; one claim of that number, at that price, runs
func TestANumberIsClaimedOnceAndNeverGivenBackUnasked(t *testing.T) {
	const number = "+576011234567"
	count := mandate.Quantity{Kind: mandate.KindCount}
	card := func(action string, n int64, q mandate.Quantity) mandate.Mandate {
		m := homeCard("card-"+action, 2000, 0)
		g := mandate.Grant{Action: action, Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}, Resources: &mandate.ResourceScope{Parameter: "number", Values: []string{number}}}
		if action == "phone_number_claim" {
			g.PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "credits"}, Max: 2000}}
		}
		m.Grants, m.Aggregates = []mandate.Grant{g}, []mandate.Aggregate{{Quantity: q, Limit: n, Window: mandate.WindowLifetime}}
		return m
	}
	call := func(action, number string, credits int64) mandate.Request {
		r := countedAsk(mandate.ClassMoney)
		r.Action, r.Parameters = action, map[string]int64{}
		r.Resources = map[string]string{"number": number}
		if credits > 0 {
			r.Parameters, r.AmountArg, r.AmountUnit = map[string]int64{"credits": credits}, "credits", "credits"
		}
		return r
	}
	claim, perNumber := card("phone_number_claim", 1, count), card("phone_number_claim", 1, mandate.Quantity{Kind: mandate.KindCount, Per: "number"})
	release := card("phone_number_release", 1, count)
	for name, c := range map[string]struct {
		card mandate.Mandate
		call mandate.Request
		used int64
		runs bool
	}{
		"the number, once":               {claim, call("phone_number_claim", number, 2000), 0, true},
		"again":                          {claim, call("phone_number_claim", number, 2000), 1, false},
		"another number":                 {claim, call("phone_number_claim", "+593211234567", 2000), 0, false},
		"for more credits":               {claim, call("phone_number_claim", number, 4000), 0, false},
		"with its credits left out":      {claim, call("phone_number_claim", number, 0), 0, false},
		"once for each number":           {perNumber, call("phone_number_claim", number, 2000), 0, false},
		"given back on a Card for it":    {release, call("phone_number_release", number, 0), 0, false},
		"given back on the claim's Card": {claim, call("phone_number_release", number, 0), 0, false},
	} {
		d, err := mandate.Trial([]mandate.Mandate{c.card}, c.call, used(c.used), base)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if runs := d.Allowed() && d.Outcome != mandate.OutcomeNotCovered; runs != c.runs {
			t.Errorf("%s: %+v", name, d)
		}
	}
}
