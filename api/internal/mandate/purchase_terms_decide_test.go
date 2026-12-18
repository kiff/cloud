package mandate_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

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
	r.Purchase, r.PurchaseAmount, r.PurchaseCurrency = true, amount, currency
	return r
}

// Invariant: a purchase is drawn at the case's most it can charge, in the
// case's currency. A purchase whose case names no amount, or no currency,
// is outside the Card, never drawn as 0, and the day keeps its room.
// Category: money
// Attack: a case opened with no most (0) or no currency, so the pay draws nothing on the Card's day
// Refused: outside the Card, the amount uncountable
func TestAPurchaseWithNoAmountOrCurrencyIsNeverDrawnAsNothing(t *testing.T) {
	ctx := context.Background()
	s := seeded(t, buyingMandate())
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	for name, r := range map[string]mandate.Request{
		"no amount":   pay(0, "EUR", nil),
		"no currency": pay(4000, "", nil),
		"no either":   pay(0, "", map[string]int64{mandate.PurchaseAmountParam: 1}),
	} {
		if d, err := a.Authorize(ctx, "t1", "p-"+name, r); err != nil || d.Allowed() {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
	}
	for i, amount := range []int64{5000, 3000} {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("p-day-%d", i), pay(amount, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("the day's room after the refused ones, %d: %+v %v", i, d, err)
		}
	}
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

// Invariant: PerHour counts the pay action's purchases over the last 60
// minutes (WindowRollingHour): at the hour's edge a purchase is refused
// while the hour's count is full, and goes once the first purchase has left
// the window.
// Category: money
// Attack: a loop of small buys right at the hour's edge
// Refused: the purchase past the hour's count, until the oldest leaves the last 60 minutes
func TestAPurchaseRulesHourCountsTheLastSixtyMinutes(t *testing.T) {
	ctx := context.Background()
	m := buyingMandate()
	m.Grants[0].Purchase.PerDayCount, m.Grants[0].Purchase.PerDay = 50, 100000
	s := seeded(t, m)
	now := base
	a := mandate.NewAuthorizer(s, nil, func() time.Time { return now })
	a.ReadsPurchaseTerms(true)
	for i := 0; i < 5; i++ {
		now = base.Add(time.Duration(i) * time.Minute)
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("h-%d", i), pay(100, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("purchase %d in the hour: %+v %v", i, d, err)
		}
	}
	now = base.Add(59*time.Minute + 59*time.Second)
	if d, err := a.Authorize(ctx, "t1", "h-edge", pay(100, "EUR", nil)); err != nil || d.Allowed() {
		t.Fatalf("at 59:59 with the hour's count full: %+v %v", d, err)
	}
	now = base.Add(60*time.Minute + time.Second)
	if d, err := a.Authorize(ctx, "t1", "h-after", pay(100, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("once the first purchase left the hour: %+v %v", d, err)
	}
}

// Invariant: with the terms read, a purchase past its own rule (per
// purchase, the day's amount or count, the hour, or another currency) is
// refused on any Card, never held, and the owner's approve-once can never
// pass it. The Card's own on_exceed stands for everything else: on a Card
// that holds for its owner, an ask-each-time purchase within its rule still
// comes home, and a call that isn't a purchase is decided as before.
// Category: money
// Attack: a purchase past its rule held for the owner's approve-once, which waives the Card's limits
// Refused: past the rule's own terms, with no hold; the owner's asks still held
func TestAPurchasePastItsRuleIsRefusedWhileItsAsksComeHome(t *testing.T) {
	ctx := context.Background()
	card := buyingMandate()
	card.OnExceed = mandate.OnExceedOwner
	card.Grants[0].Purchase.Mode = mandate.PurchaseAskEachTime
	s := seeded(t, card)
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	asked := func(amount int64, currency string) mandate.Request {
		r := pay(amount, currency, nil)
		r.OwnerAsk = "this buys something, and its Card asks you each time"
		return r
	}
	refused := func(name string, r mandate.Request) {
		t.Helper()
		d, err := a.Authorize(ctx, "t1", "p-"+name, r)
		if err != nil || d.Allowed() || d.ExceptionID != "" || d.NewlyHeld {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
	}
	// Within the rule: the owner's ask comes home, and their approve-once
	// lets it draw.
	d, err := a.Authorize(ctx, "t1", "p-first", asked(4000, "EUR"))
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == "" {
		t.Fatalf("an ask-each-time purchase within its rule: %+v %v", d, err)
	}
	if _, err := s.ApproveOnce(ctx, "t1", d.ExceptionID, "owner", base); err != nil {
		t.Fatal(err)
	}
	if d, err := a.Authorize(ctx, "t1", "p-first", asked(4000, "EUR")); err != nil || !d.Allowed() {
		t.Fatalf("approved once: %+v %v", d, err)
	}
	// Past the rule: refused, never held.
	refused("over-each", asked(6000, "EUR"))
	refused("over-day", asked(4500, "EUR"))
	refused("usd", asked(100, "USD"))
	refused("no-amount", asked(0, "EUR"))
	// Held within the rule, then the day fills before it's redeemed: the
	// owner's yes can't pass the rule.
	held, err := a.Authorize(ctx, "t1", "p-held", asked(3000, "EUR"))
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("a second purchase within the day: %+v %v", held, err)
	}
	if d, err := a.Authorize(ctx, "t1", "p-between", pay(1500, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("a purchase the Card lets through meanwhile: %+v %v", d, err)
	}
	if _, err := s.ApproveOnce(ctx, "t1", held.ExceptionID, "owner", base); err != nil {
		t.Fatal(err)
	}
	if d, err := a.Authorize(ctx, "t1", "p-held", asked(3000, "EUR")); err != nil || d.Allowed() {
		t.Fatalf("an approval past the day's amount: %+v %v", d, err)
	}
	// Not a purchase: the Card as stored, no purchase terms read.
	r := pay(6000, "EUR", nil)
	r.Purchase = false
	if d, err := a.Authorize(ctx, "t1", "p-not-a-purchase", r); err != nil || !d.Allowed() {
		t.Fatalf("not a purchase: %+v %v", d, err)
	}
}

// Invariant: a step that must commit with the Card's decision
// (Request.Along) is never run on a store with no Card transaction: the
// call is refused before anything is decided, and nothing is drawn.
// Category: money
// Attack: a purchase decided where its case can't be decided in the same commit, so the Card draws and the case is never decided
// Refused: the purchase, with nothing drawn
func TestAStepThatMustCommitWithTheCardIsRefusedWithoutACardTransaction(t *testing.T) {
	ctx := context.Background()
	s := seeded(t, buyingMandate())
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	ran := false
	r := pay(5000, "EUR", nil)
	r.Along = func(context.Context, mandate.CardTx, mandate.Decision) error { ran = true; return nil }
	d, err := a.Authorize(ctx, "t1", "p-no-tx", r)
	var along *mandate.AlongError
	if !errors.As(err, &along) || !errors.Is(err, mandate.ErrNoCardTransaction) || d.Allowed() || ran {
		t.Fatalf("a step with no Card transaction: %+v %v ran=%v", d, err, ran)
	}
	// Nothing was drawn: the day's whole room is still there.
	if d, err := a.Authorize(ctx, "t1", "p-after", pay(5000, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("the day after a refused step: %+v %v", d, err)
	}
}

// Invariant: the rule's terms are known by the terms themselves (quantity,
// window, figure and what they count), never by their quantity alone: a
// Card's own looser term on the same count, in another window, hides none
// of the rule's, so a purchase past the rule's count is still refused on an
// owner Card, never held for an approval.
// Category: money
// Attack: an owner Card with its own count of the pay action on a rolling hour hides the rule's day count, so the purchase past it comes home and an approval passes it
// Refused: past the rule's day count, with no hold
func TestACardsOwnTermOnTheSameCountHidesNoneOfTheRules(t *testing.T) {
	ctx := context.Background()
	card := buyingMandate()
	card.OnExceed = mandate.OnExceedOwner
	card.Grants[0].Purchase.PerDayCount = 3
	card.Grants[0].Purchase.PerHour = 0
	card.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"CHECKOUT_PAY"}},
		Limit: 100, Window: mandate.WindowRollingHour}}
	s := seeded(t, card)
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	for i := 0; i < 3; i++ {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("p-%d", i), pay(100, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("purchase %d within the rule: %+v %v", i, d, err)
		}
	}
	if d, err := a.Authorize(ctx, "t1", "p-fourth", pay(100, "EUR", nil)); err != nil || d.Allowed() || d.ExceptionID != "" || d.NewlyHeld {
		t.Fatalf("past the rule's day count beside the Card's own hourly count: %+v %v", d, err)
	}
}

// Invariant: a Card's own term on the same count as the rule's is the
// owner's, never read as the rule's: past it, and within the rule, the
// purchase comes home on an owner Card as the Card says.
// Category: money
// Attack: a Card's own term refused as if it were the rule's, so the owner is never asked
// Refused: nothing; held for the owner
func TestACardsOwnTermOnTheSameCountStaysTheOwners(t *testing.T) {
	ctx := context.Background()
	card := buyingMandate()
	card.OnExceed = mandate.OnExceedOwner
	card.Grants[0].Purchase.PerDayCount = 3
	card.Grants[0].Purchase.PerHour = 0
	card.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"CHECKOUT_PAY"}},
		Limit: 2, Window: mandate.WindowRollingHour}}
	s := seeded(t, card)
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	for i := 0; i < 2; i++ {
		if d, err := a.Authorize(ctx, "t1", fmt.Sprintf("p-%d", i), pay(100, "EUR", nil)); err != nil || !d.Allowed() {
			t.Fatalf("purchase %d within both: %+v %v", i, d, err)
		}
	}
	if d, err := a.Authorize(ctx, "t1", "p-third", pay(100, "EUR", nil)); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("past the Card's own hourly count, within the rule's day: %+v %v", d, err)
	}
}

// Invariant: the rule's own per-purchase figure is refused on a Card that
// sends what it can't allow to its owner, as on one that refuses: a
// purchase over it is never held, so no approve-once can waive it.
// Category: money
// Attack: a buy over the per-purchase figure on an owner Card, held for the owner and approved once past the rule
// Refused: the purchase, with nothing held and nothing drawn
func TestAPurchaseOverItsPerPurchaseFigureIsRefusedOnAnOwnerCard(t *testing.T) {
	ctx := context.Background()
	card := buyingMandate()
	card.OnExceed = mandate.OnExceedOwner
	s := seeded(t, card)
	a := mandate.NewAuthorizer(s, nil, at(base))
	a.ReadsPurchaseTerms(true)
	d, err := a.Authorize(ctx, "t1", "p-over", pay(6000, "EUR", nil))
	if err != nil || d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired || d.ExceptionID != "" || d.NewlyHeld {
		t.Fatalf("over the per-purchase figure on an owner Card: %+v %v", d, err)
	}
	if d, err := a.Authorize(ctx, "t1", "p-within", pay(5000, "EUR", nil)); err != nil || !d.Allowed() {
		t.Fatalf("at the per-purchase figure, with the day's room untouched: %+v %v", d, err)
	}
}
