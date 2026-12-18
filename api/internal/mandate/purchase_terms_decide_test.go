package mandate_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

func buyingMandate() mandate.Mandate {
	return mandate.Mandate{
		ID: "mdt-buy", TenantID: "t1", Subject: "agent://buyer", Domain: "billing", Environment: "prod",
		OnExceed: mandate.OnExceedRefuse,
		Grants: []mandate.Grant{{Action: "CHECKOUT_PAY", Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits,
			Currency: "EUR", PerPurchase: 5000, PerDay: 8000, PerDayCount: 5, PerHour: 5}}},
		ValidFrom: base.Add(-24 * 3600e9), ValidUntil: base.Add(24 * 3600e9),
	}
}

func pay(amount int64, currency string, agentSays map[string]int64) mandate.Request {
	r := req("agent://buyer", "CHECKOUT_PAY", "", agentSays)
	r.PurchaseAmount, r.PurchaseCurrency = amount, currency
	return r
}

// Invariant: with the purchase rule read as the Card's terms (3.4 step 3,
// KIFF_PURCHASE_TERMS), a purchase is drawn on the Card's own ledger: one
// over the rule's per-purchase figure, or past its day's total, is outside
// the Card. The amount is KIFF's (the case's most it can charge), never the
// agent's: a value the agent puts under the same name is ignored. A
// purchase in another currency than the rule's reads no terms from it. With
// the switch off, the Card decides as before.
// Category: money
// Attack: an agent sends the purchase amount itself as a small number, or buys past the day's total in several small purchases
// Refused: outside the Card, by the Card's own per-call and day terms, under its lock
func TestAPurchaseIsDrawnOnTheCardsOwnLedger(t *testing.T) {
	ctx := context.Background()
	s := seeded(t, buyingMandate())
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)

	if d, err := a.Authorize(ctx, "t1", "p-over", pay(6000, "EUR", nil)); err != nil || d.Allowed() {
		t.Fatalf("over the per-purchase figure: %+v %v", d, err)
	}
	// The agent's own value under KIFF's name is never the amount.
	if d, err := a.Authorize(ctx, "t1", "p-lie", pay(6000, "EUR", map[string]int64{mandate.PurchaseAmountParam: 1})); err != nil || d.Allowed() {
		t.Fatalf("the agent naming the amount: %+v %v", d, err)
	}
	for i, amount := range []int64{4000, 4000} {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("p-%d", i), pay(amount, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("purchase %d within the day: %+v %v", i, d, err)
		}
	}
	if d, err := a.Authorize(ctx, "t1", "p-past", pay(100, "EUR", nil)); err != nil || d.Allowed() {
		t.Fatalf("past the day's total: %+v %v", d, err)
	}

	// Another currency than the rule's is outside the Card, never summed
	// into its day: a USD purchase under a EUR rule is refused, and the EUR
	// day still has its room.
	s2 := seeded(t, buyingMandate())
	b := mandate.NewAuthorizer(s2, nil, at(base))
	b.ReadsPurchaseTerms(true)
	if d, err := b.Authorize(ctx, "t1", "p-usd", pay(100, "USD", nil)); err != nil || d.Allowed() {
		t.Fatalf("a USD purchase under a EUR rule: %+v %v", d, err)
	}
	if d, err := b.Authorize(ctx, "t1", "p-eur", pay(5000, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("the EUR day after a refused USD buy: %+v %v", d, err)
	}

	// The switch off: the Card decides as before, with no purchase terms.
	s3 := seeded(t, buyingMandate())
	off := mandate.NewAuthorizer(s3, nil, at(base))
	if d, err := off.Authorize(ctx, "t1", "p-off", pay(6000, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("switch off: %+v %v", d, err)
	}
}

// Invariant: a purchase rule's terms count only the pay action's own calls
// (Quantity.Actions), so the Card's other calls, its lookups, never spend
// the purchases' count or day.
// Category: money
// Attack: a Card's lookups are counted against its purchases, or its purchases slip past a count the lookups already filled
// Refused: neither: 20 lookups leave every purchase of the day's count, and the sixth purchase is refused
func TestAPurchaseRulesTermsCountOnlyItsOwnPayCalls(t *testing.T) {
	ctx := context.Background()
	m := buyingMandate()
	m.Grants = append(m.Grants, mandate.Grant{Action: "CHARGE_LOOKUP"})
	s := seeded(t, m)
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	for i := 0; i < 20; i++ {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("look-%d", i), req("agent://buyer", "CHARGE_LOOKUP", "", nil)); err != nil || !d.Allowed() {
			t.Fatalf("lookup %d: %+v %v", i, d, err)
		}
	}
	for i := 0; i < 5; i++ {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("buy-%d", i), pay(100, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("purchase %d after 20 lookups: %+v %v", i, d, err)
		}
	}
	if d, err := a.Authorize(ctx, "t1", "buy-6", pay(100, "EUR", nil)); err != nil || d.Allowed() {
		t.Fatalf("the sixth purchase of the day's count: %+v %v", d, err)
	}
}
