package mandate_test

import (
	"reflect"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a buying grant's purchase rule reads as the Card's own terms, each figure the rule sets and no other, beside the Card's own terms and never in their place; its counts count the grant's own calls only
// Category: money
// Attack: the read drops a figure (a day's count), turns an unset figure into a default, replaces a total the Card already holds, or counts every call on the Card, so a lookup spends the purchase count or a purchase escapes a figure the owner set
// Refused: nothing here; the decision then refuses a purchase past any of the terms
func TestAPurchaseRuleReadsAsTheCardsOwnTerms(t *testing.T) {
	const amount = "amount_cents"
	rule := &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 500, PerDay: 1500, PerHour: 2, PerDayCount: 3, Categories: []string{"stationery"}}
	own := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 50, Window: mandate.WindowCalendarDay}
	card := mandate.Mandate{ID: "c", Subject: "agent://buyer", Domain: "gateway", OnExceed: mandate.OnExceedRefuse,
		Grants: []mandate.Grant{
			{Action: "browse_checkout"},
			{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: rule,
				PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: amount}, Max: 900}}},
		},
		Aggregates: []mandate.Aggregate{own}}
	before := card
	before.Grants = append([]mandate.Grant(nil), card.Grants...)
	got := mandate.WithPurchaseTerms(card, amount)

	pay := []string{"browse_pay"}
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: amount}
	wantPer := []mandate.PerActionLimit{{Quantity: sum, Max: 900}, {Quantity: sum, Max: 500}}
	if !reflect.DeepEqual(got.Grants[1].PerAction, wantPer) {
		t.Errorf("the pay's per-call figures: %+v, want the Card's own and the rule's", got.Grants[1].PerAction)
	}
	if len(got.Grants[0].PerAction) != 0 {
		t.Errorf("a grant that doesn't buy got per-call figures: %+v", got.Grants[0].PerAction)
	}
	wantTotals := []mandate.Aggregate{own,
		{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: amount, Actions: pay}, Limit: 1500, Window: mandate.WindowCalendarDay, Measure: mandate.MeasureAttempts},
		{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: pay}, Limit: 3, Window: mandate.WindowCalendarDay, Measure: mandate.MeasureAttempts},
		{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: pay}, Limit: 2, Window: mandate.WindowRollingHour, Measure: mandate.MeasureAttempts},
	}
	if !reflect.DeepEqual(got.Aggregates, wantTotals) {
		t.Errorf("the totals: %+v\nwant the Card's own, then the rule's: %+v", got.Aggregates, wantTotals)
	}
	if !reflect.DeepEqual(card, before) {
		t.Error("the signed Card was changed by its read")
	}

	// An ask-each-time rule with no figures maps to no term.
	bare := card
	bare.Grants = []mandate.Grant{{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
		Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", Categories: []string{"stationery"}}}}
	bare.Aggregates = nil
	if per, totals := mandate.PurchaseTerms(bare.Grants[0], amount); len(per) != 0 || len(totals) != 0 {
		t.Errorf("a rule with no figures read as terms: %+v %+v", per, totals)
	}
}
