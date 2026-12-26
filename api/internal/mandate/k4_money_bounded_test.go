package mandate_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// moneyAsk is a money K4 call of amount cents that asks its owner unless its
// Cards answer it, as KIFF sends a money call no tool code asks for
// (classInto).
func moneyAsk(cents int64) mandate.Request {
	r := countedAsk("money")
	r.Parameters = map[string]int64{"amount_cents": cents}
	r.AmountArg, r.AmountUnit = "amount_cents", "EUR"
	return r
}

// bounded is a Card that opens money for the refund, runs up to perAction a
// refund on its own and up to day a day, and holds what's outside it for its
// owner.
func bounded(id string, perAction, day int64) mandate.Mandate {
	m := homeCard(id, perAction, day)
	m.Grants[0].Opens = []mandate.Opening{{Class: "money", Within: true}}
	return m
}

// Invariant: on K4, a money call runs on its own exactly when every covering Card in force opened money for it and
// bounds it as the owner signed: a per-action limit on the amount the call carries, and a total of the owner's over a
// window that counts it; over the per-action amount, or past the total, it is outside the Card, held or refused as
// the Card says
// Category: authority
// Attack: a refund on a Card that opened money with no per-action limit, only a call count, only KIFF's own ceiling,
// a total per item, no amount on the call, or the amount given twice; or two Cards neither of which bounds it; or a tool whose own code asks (a key
// KIFF holds), hoping the Cards answer it alone
// Refused: held for the owner unless every covering Card opened money and holds both bounds on the call's amount;
// over either, outside the Card; an ask the gateway sent for the tool is never answered by a Card
func TestAMoneyCallRunsWithinTheBoundsOfACardThatOpensIt(t *testing.T) {
	trial := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	five := bounded("card-5", 500, 5000) // up to €5 a refund, €50 a day
	if d := trial([]mandate.Mandate{five}, moneyAsk(400), 0); !d.Allowed() {
		t.Errorf("€4 under a €5 limit and a day total: %+v", d)
	}
	if d := trial([]mandate.Mandate{five}, moneyAsk(500), 4500); !d.Allowed() {
		t.Errorf("€5, the day total's last €5: %+v", d)
	}
	if d := trial([]mandate.Mandate{five}, moneyAsk(600), 0); d.Allowed() || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("€6 over a €5 limit: %+v", d)
	}
	if d := trial([]mandate.Mandate{five}, moneyAsk(400), 4800); d.Allowed() || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("€4 past the day total: %+v", d)
	}
	stop := bounded("card-s", 500, 5000)
	stop.OnExceed = mandate.OnExceedRefuse
	if d := trial([]mandate.Mandate{stop}, moneyAsk(400), 0); !d.Allowed() {
		t.Errorf("€4 inside a Card set to stop: %+v", d)
	}
	if d := trial([]mandate.Mandate{stop}, moneyAsk(400), 4800); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Errorf("€4 past the day total of a Card set to stop: %+v", d)
	}

	asks := func(name string, ms []mandate.Mandate, r mandate.Request) {
		t.Helper()
		if d := trial(ms, r, 0); d.Outcome != mandate.OutcomeOwnerRequired || d.Reason == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	noPerAction := bounded("card-np", 500, 5000)
	noPerAction.Grants[0].PerAction = nil
	asks("no per-action limit", []mandate.Mandate{noPerAction}, moneyAsk(400))
	countOnly := bounded("card-c", 500, 5000)
	countOnly.Grants[0].PerAction = nil
	countOnly.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}
	asks("ten calls a day, no amount limit", []mandate.Mandate{countOnly}, moneyAsk(400))
	noTotal := bounded("card-nt", 500, 5000)
	noTotal.Aggregates = nil
	asks("no total", []mandate.Mandate{noTotal}, moneyAsk(400))
	guardOnly := bounded("card-g", 500, 5000)
	guardOnly.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}
	asks("only KIFF's own ceiling", []mandate.Mandate{guardOnly}, moneyAsk(400))
	perItem := bounded("card-pi", 500, 5000)
	perItem.Aggregates[0].Quantity.Per = "invoice"
	asks("a total per item", []mandate.Mandate{perItem}, moneyAsk(400))
	zero := bounded("card-0", 500, 0)
	asks("a total of 0", []mandate.Mandate{zero}, moneyAsk(400))
	otherSum := bounded("card-o", 500, 5000)
	otherSum.Aggregates[0].Quantity.Parameter = "fee_cents"
	asks("a total on an amount the call doesn't carry", []mandate.Mandate{otherSum}, moneyAsk(400))
	noAmount := moneyAsk(400)
	noAmount.Parameters = map[string]int64{}
	asks("no amount on the call", []mandate.Mandate{five}, noAmount)
	twice := moneyAsk(400)
	twice.Parameters = map[string]int64{"amount_cents": 400, "AMOUNT_CENTS": 90000}
	if d := trial([]mandate.Mandate{five}, twice, 0); d.Allowed() {
		t.Errorf("the amount given twice: %+v", d)
	}
	if mandate.BoundedMoney([]mandate.Mandate{five}, twice, base) {
		t.Error("the amount given twice is read as bounded")
	}
	// A total of 0 is no bound, read directly: Evaluate holds every call past
	// it, so only a €0 call could reach it, and that one asks too.
	if mandate.BoundedMoney([]mandate.Mandate{zero}, moneyAsk(400), base) {
		t.Error("a total of 0 is read as a bound")
	}
	asks("€0 under a total of 0", []mandate.Mandate{zero}, moneyAsk(0))
	// Bounds on a number beside the amount bound nothing: a Card capping a
	// fee runs no €900 refund that carries a €1 fee.
	side := bounded("card-f", 500, 5000)
	side.Grants[0].PerAction[0].Quantity.Parameter = "fee_cents"
	side.Aggregates[0].Quantity.Parameter = "fee_cents"
	big := moneyAsk(90000)
	big.Parameters["fee_cents"] = 100
	asks("bounds on a side number", []mandate.Mandate{side}, big)
	// With no amount argument named, no sum is the amount: it asks.
	unnamed := moneyAsk(400)
	unnamed.AmountArg = ""
	asks("no amount argument named", []mandate.Mandate{five}, unnamed)
	uncountable := moneyAsk(400)
	uncountable.Uncountable = map[string]bool{"amount_cents": true}
	if d := trial([]mandate.Mandate{five}, uncountable, 0); d.Allowed() {
		t.Errorf("an amount that can't be counted: %+v", d)
	}
	asks("two Cards, neither with a per-action limit", []mandate.Mandate{noPerAction, countOnly}, moneyAsk(400))
	asks("two Cards, neither with a total of the owner's", []mandate.Mandate{noTotal, guardOnly}, moneyAsk(400))
	for _, code := range []string{"sealed_money", "each_call", "second_refund", "no_request_id", "run_record"} {
		toolAsks := moneyAsk(400)
		toolAsks.OwnerAsk, toolAsks.OwnerAskUnlessCounted = code, false
		asks("the tool's own ask, "+code, []mandate.Mandate{five}, toolAsks)
	}
	offK4 := moneyAsk(400)
	offK4.K4 = false
	asks("off K4", []mandate.Mandate{five}, offK4)

	// Signed before the words that a money call runs within the bounds:
	// each call asks, whatever the Card bounds, until it's signed again.
	before := bounded("card-before", 500, 5000)
	before.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
	asks("a Card signed before the words, with both bounds", []mandate.Mandate{before}, moneyAsk(400))
	asks("one of two Cards signed before the words", []mandate.Mandate{five, before}, moneyAsk(400))

	// Not opened: refused, as before.
	if d := trial([]mandate.Mandate{homeCard("card-x", 500, 5000)}, moneyAsk(400), 0); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("not opened: %+v", d)
	}
}

// Invariant: a rule written as two Cards that both cover the call, one holding it for its owner over a per-action
// amount and one stopping it at a day's total, bounds a money call as one Card holding both would: it runs within
// both on its own, over the per-action amount it is held, past the day's total it is refused, and every covering Card
// must still have opened money
// Category: authority
// Attack: one of the two Cards left out, or one that never opened money, hoping the other's bound lets the call run
// Refused: held for the owner (or stopped, on a Card set to stop) unless the covering Cards together hold both bounds
// and each opened money; a Card that didn't open it closes the call
func TestAMoneyRuleWrittenAsTwoCardsRunsWithinBoth(t *testing.T) {
	trial := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	// Held over €5 a refund, with only KIFF's own ceiling as a total.
	held := bounded("card-held", 500, 5000)
	held.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}
	// Stopped past €50 a day, with no per-action limit.
	stop := bounded("card-stop", 500, 5000)
	stop.Grants[0].PerAction = nil
	stop.OnExceed = mandate.OnExceedRefuse
	both := []mandate.Mandate{held, stop}

	if d := trial(both, moneyAsk(400), 0); !d.Allowed() {
		t.Errorf("€4 under the held Card's €5 and the stopping Card's day: %+v", d)
	}
	if d := trial(both, moneyAsk(600), 0); d.Allowed() || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("€6 over the held Card's €5: %+v", d)
	}
	if d := trial(both, moneyAsk(400), 4800); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Errorf("€4 past the stopping Card's day: %+v", d)
	}
	for name, ms := range map[string][]mandate.Mandate{"the held Card alone": {held}, "the stopping Card alone": {stop}} {
		if d := trial(ms, moneyAsk(400), 0); d.Allowed() || d.Reason == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if d := trial(both, moneyAsk(500), 5000); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Errorf("the 11th €5 of a €50 day: %+v", d)
	}
	revoked := stop
	gone := base.Add(-time.Hour)
	revoked.RevokedAt = &gone
	if d := trial([]mandate.Mandate{held, revoked}, moneyAsk(400), 0); d.Allowed() {
		t.Errorf("the total's Card revoked: %+v", d)
	}
	stopBefore := stop
	stopBefore.Grants = []mandate.Grant{stop.Grants[0]}
	stopBefore.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
	if d := trial([]mandate.Mandate{held, stopBefore}, moneyAsk(400), 0); d.Allowed() {
		t.Errorf("the total's Card signed before the words: %+v", d)
	}
	shut := homeCard("card-shut", 500, 5000) // covers the refund, never opened money
	if d := trial([]mandate.Mandate{held, stop, shut}, moneyAsk(400), 0); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("a third covering Card that didn't open money: %+v", d)
	}
}

// Invariant: the money a Card lets run on its own is counted when it is decided, in the Card's own draw: ten refunds
// of €4 at once under €5 each and €20 a day run five, and hold the rest for the owner
// Category: authority
// Attack: refunds sent in parallel, each checked against the day before any is counted, so all of them run
// Refused: the sixth and later are held for the owner
func TestParallelMoneyCallsRunOnlyWithinTheDayTotal(t *testing.T) {
	// A real deployment locks each Card (idempotency.AdvisoryLocker); the
	// in-process lock stands in for it, as for the other concurrent decisions.
	s := mandate.NewMemoryStore()
	if err := s.Issue(t.Context(), bounded("card-20", 500, 2000), "owner@x"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(s, &mutexLocker{}, at(base))
	var mu sync.Mutex
	allowed, held := 0, 0
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := a.Authorize(t.Context(), tenantID, "p-refund-"+string(rune('a'+i)), moneyAsk(400))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("refund %d: %v", i, err)
			case d.Allowed():
				allowed++
			case d.Outcome == mandate.OutcomeOwnerRequired:
				held++
			default:
				t.Errorf("refund %d: %+v", i, d)
			}
		}()
	}
	wg.Wait()
	if allowed != 5 || held != 5 {
		t.Fatalf("ran %d and held %d, want 5 and 5", allowed, held)
	}
	// The day is full: a further €1 is held too.
	if d, err := a.Authorize(t.Context(), tenantID, "p-refund-z", moneyAsk(100)); err != nil || d.Allowed() {
		t.Fatalf("a refund past a full day: %+v %v", d, err)
	}
}

// Invariant: "Allow this from now on" on a money hold offers only a change that would stop the ask: the figure a
// bounded Card held the call past, never a change to a Card that bounds no amount, where a count would still ask
// Category: authority
// Attack: an owner told a change would let this refund run alone, on a Card where it would still ask each time
// Refused: no change offered for a money call its Cards don't bound
func TestAllowOnAMoneyHoldOffersOnlyTheFigureItWasHeldPast(t *testing.T) {
	r := newRig(t, bounded("card-5", 500, 5000))
	if d, err := r.a.Authorize(t.Context(), tenantID, "p-six", moneyAsk(600)); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("€6 not held: %+v %v", d, err)
	}
	_, changes, _, why := mandate.Allow(r.cards(), r.held("p-six"), false, r.clock)
	if why != "" || len(changes) != 1 || changes[0].Kind != mandate.AllowPerAction || *changes[0].After != 600 {
		t.Fatalf("over the per-action amount: %q %+v", why, changes)
	}
	open := bounded("card-np", 500, 5000)
	open.Grants[0].PerAction = nil
	r = newRig(t, open)
	if d, err := r.a.Authorize(t.Context(), tenantID, "p-four", moneyAsk(400)); err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("€4 on an unbounded Card not held: %+v %v", d, err)
	}
	if _, changes, _, why := mandate.Allow(r.cards(), r.held("p-four"), false, r.clock); why != mandate.AllowNoneNoChange || len(changes) != 0 {
		t.Fatalf("a Card that bounds no amount: %q %+v", why, changes)
	}
}

// Invariant: across a rule written as two Cards, the money each lets run on its own is counted when it is decided,
// in both Cards' draws: ten refunds of €4 at once under a held Card's €5 a refund and a stopping Card's €20 a day run
// five, and stop the rest
// Category: authority
// Attack: refunds sent in parallel under the pair, each checked against the day before any is counted
// Refused: the sixth and later are stopped by the day's total
func TestParallelMoneyCallsUnderTwoCardsRunOnlyWithinTheDayTotal(t *testing.T) {
	s := mandate.NewMemoryStore()
	held := bounded("card-held", 500, 2000)
	held.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}
	stop := bounded("card-stop", 500, 2000)
	stop.Grants[0].PerAction = nil
	stop.OnExceed = mandate.OnExceedRefuse
	for _, m := range []mandate.Mandate{held, stop} {
		if err := s.Issue(t.Context(), m, "owner@x"); err != nil {
			t.Fatal(err)
		}
	}
	a := mandate.NewAuthorizer(s, &mutexLocker{}, at(base))
	var mu sync.Mutex
	allowed, stopped := 0, 0
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := a.Authorize(t.Context(), tenantID, "p-pair-"+string(rune('a'+i)), moneyAsk(400))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("refund %d: %v", i, err)
			case d.Allowed():
				allowed++
			case d.Outcome == mandate.OutcomeLimitReached:
				stopped++
			default:
				t.Errorf("refund %d: %+v", i, d)
			}
		}()
	}
	wg.Wait()
	if allowed != 5 || stopped != 5 {
		t.Fatalf("ran %d and stopped %d, want 5 and 5", allowed, stopped)
	}
}

// Invariant: only a money opening says it runs within the Card's bounds, and a Card that comes to say it, where it
// asked each money call before, is a widening its owner signs as one
// Category: authority
// Attack: within on an irreversible or delete opening, or a revision that adds within to a money opening in force,
// taken as no change
// Refused: the Card is refused, and the revision lists the opening as a widening
func TestWithinIsMoneysAndAddingItWidens(t *testing.T) {
	g := bounded("card-w", 500, 5000).Grants[0]
	specs := []domain.ActionSpec{{Name: g.Action, AllowedStates: g.EntityStates, Parameters: []domain.ParameterSpec{{Name: "amount_cents", Type: "integer"}}}}
	if err := mandate.Validate(bounded("card-w", 500, 5000), specs); err != nil {
		t.Fatalf("money within: %v", err)
	}
	for _, class := range []string{mandate.ClassIrreversible, mandate.ClassDelete} {
		m := bounded("card-w", 500, 5000)
		m.Grants[0].Opens = []mandate.Opening{{Class: class, Within: true}}
		if err := mandate.Validate(m, specs); err == nil || !strings.Contains(err.Error(), "within") {
			t.Errorf("within on %s: %v", class, err)
		}
	}
	before := bounded("card-w", 500, 5000)
	before.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassMoney}}
	after := bounded("card-w", 500, 5000)
	opens := false
	for _, w := range mandate.Widens(&before, after) {
		opens = opens || (w.Opening != nil && w.Opening.Within)
	}
	if !opens {
		t.Errorf("adding within to a money opening isn't a widening: %+v", mandate.Widens(&before, after))
	}
	if ws := mandate.Widens(&after, after); len(ws) != 0 {
		t.Errorf("the same Card again widens: %+v", ws)
	}
}

// Invariant: for a gateway money call (no entity state), the served gate's read of the Cards beside each other bounds the
// call exactly when the decision does: MoneyBounded on the Card's grant equals BoundedMoney on the same Cards
// Category: authority
// Attack: the served gate says "each call asks you first" while the decision runs the call within its figures (a state-scoped
// Card without within beside it), or "limits" where the decision asks (a state-scoped total or cap the call never meets)
// Refused: a beside grant counts only where it applies to a call with no entity state, as grantsFor applies it
func TestTheServedMoneyReadBoundsAGatewayCallExactlyWhenTheDecisionDoes(t *testing.T) {
	// A gateway call: no entity state, on grants that name none.
	gateway := func(id string) mandate.Mandate {
		m := bounded(id, 500, 5000)
		m.Grants = append([]mandate.Grant(nil), m.Grants...)
		m.Grants[0].EntityStates = nil
		return m
	}
	call := moneyAsk(100)
	call.EntityState = ""
	scoped := func(m mandate.Mandate, states ...string) mandate.Mandate {
		m.Grants = append([]mandate.Grant(nil), m.Grants...)
		m.Grants[0].EntityStates = states
		return m
	}
	noWithin := func(m mandate.Mandate) mandate.Mandate {
		m.Grants = append([]mandate.Grant(nil), m.Grants...)
		m.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
		return m
	}
	noTotal := func(m mandate.Mandate) mandate.Mandate { m.Aggregates = nil; return m }
	noCap := func(m mandate.Mandate) mandate.Mandate {
		m.Grants = append([]mandate.Grant(nil), m.Grants...)
		m.Grants[0].PerAction = nil
		return m
	}
	// Two grants of the action on one Card, in this order: the decision
	// reads the Card's opening (Opened, openedWithin), never one grant's.
	twice := func(m mandate.Mandate, first, second mandate.Grant) mandate.Mandate {
		m.Grants = []mandate.Grant{first, second}
		return m
	}
	a := gateway("a")
	within, without := a.Grants[0], noWithin(a).Grants[0]
	stateWithin := scoped(a, "DISPUTED").Grants[0]
	uncapped := noCap(a).Grants[0]
	// opened opens money for one value of currency, within or not.
	opened := func(m mandate.Mandate, within bool, values ...string) mandate.Mandate {
		m.Grants = append([]mandate.Grant(nil), m.Grants...)
		m.Grants[0].Opens = nil
		for _, v := range values {
			m.Grants[0].Opens = append(m.Grants[0].Opens, mandate.Opening{Class: "money", Argument: "currency", Value: v, Within: within})
		}
		return m
	}
	eur := map[string]string{"currency": "EUR"}
	for _, c := range []struct {
		why    string
		card   mandate.Mandate
		beside mandate.Mandate
		args   map[string]string
	}{
		{"a grant opened within only for EUR, an EUR call", opened(a, true, "EUR"), opened(a, true, "EUR"), eur},
		{"a grant opened within only for EUR, beside a Card opened within for every call", opened(a, true, "EUR"), gateway("b"), eur},
		{"a grant opened within only for EUR, beside a Card opened within only for USD", opened(a, true, "EUR"), opened(gateway("b"), true, "USD"), eur},
		{"a grant opened only for EUR, not within", opened(a, false, "EUR"), opened(a, false, "EUR"), eur},
		{"a grant opened within for EUR and USD, an EUR call", opened(a, true, "EUR", "USD"), gateway("b"), eur},
		{"a bounded Card beside itself", a, a, nil},
		{"a state-scoped Card without within", a, noWithin(scoped(gateway("b"), "DISPUTED")), nil},
		{"a Card without within for every state", a, noWithin(gateway("b")), nil},
		{"a state-scoped Card with within", a, scoped(gateway("b"), "DISPUTED"), nil},
		{"the total on another Card for every state", noTotal(a), noCap(gateway("b")), nil},
		{"the total on a state-scoped Card", noTotal(a), noCap(scoped(gateway("b"), "DISPUTED")), nil},
		{"the cap on a state-scoped Card", noCap(a), noTotal(scoped(gateway("b"), "DISPUTED")), nil},
		{"the cap on another Card for every state", noCap(a), noTotal(gateway("b")), nil},
		{"a Card beside opened within by one grant and not by the other", a, twice(gateway("b"), within, without), nil},
		{"a Card beside opened within by its second grant", a, twice(gateway("b"), without, within), nil},
		{"a Card beside opened within only by a state-scoped grant", a, twice(gateway("b"), without, stateWithin), nil},
		{"the served grant without within beside its Card's grant with it", twice(a, without, within), gateway("b"), nil},
		{"the served grant with within beside its Card's grant without it", twice(a, within, without), gateway("b"), nil},
		{"the served grant without a cap beside its Card's grant with one", twice(noCap(a), uncapped, within), noCap(noTotal(gateway("b"))), nil},
		{"the served grant with a cap beside its Card's grant without one", twice(noCap(a), within, uncapped), noCap(noTotal(gateway("b"))), nil},
		{"the served grant without a cap beside a state-scoped grant with one", twice(noCap(a), uncapped, stateWithin), noCap(noTotal(gateway("b"))), nil},
	} {
		cards := []mandate.Mandate{c.card, c.beside}
		served := mandate.MoneyBounded(c.card, c.card.Grants[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, cards, base, false)
		decided := mandate.BoundedMoney(cards, withArgs(call, c.args), base)
		if served != decided {
			t.Errorf("%s: served bounded %v, decided %v", c.why, served, decided)
		}
	}
	// One grant whose values differ, EUR within and USD not: KIFF runs an EUR
	// call within its figures and asks for a USD one. The grant's one gate
	// never says "limits" while any of its calls asks.
	split := gateway("a")
	split.Grants = append([]mandate.Grant(nil), split.Grants...)
	split.Grants[0].Opens = []mandate.Opening{{Class: "money", Argument: "currency", Value: "EUR", Within: true}, {Class: "money", Argument: "currency", Value: "USD"}}
	cards := []mandate.Mandate{split}
	if !mandate.BoundedMoney(cards, withArgs(call, eur), base) || mandate.BoundedMoney(cards, withArgs(call, map[string]string{"currency": "USD"}), base) {
		t.Fatal("the split Card isn't decided as its openings say")
	}
	if mandate.MoneyBounded(split, split.Grants[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, cards, base, false) {
		t.Error("a grant served limits while its USD calls ask")
	}
	// Each opening's own calls are read as the decision reads them, on the
	// split Card alone and beside a second Card covering the same action:
	// the second Card's opening decides too, so an EUR call beside a Card
	// that opens EUR without within asks, and its line must say so.
	for _, b := range []struct {
		why    string
		beside []mandate.Mandate
	}{
		{"alone", nil},
		{"beside a Card opened within for every call", []mandate.Mandate{gateway("b")}},
		{"beside a Card opened for every call, not within", []mandate.Mandate{noWithin(gateway("b"))}},
		{"beside a Card opened only for EUR, not within", []mandate.Mandate{opened(gateway("b"), false, "EUR")}},
		{"beside a Card opened within only for EUR", []mandate.Mandate{opened(gateway("b"), true, "EUR")}},
		{"beside a Card opened within for EUR and USD", []mandate.Mandate{opened(gateway("b"), true, "EUR", "USD")}},
		{"beside a Card with the total and no cap", []mandate.Mandate{noCap(gateway("b"))}},
	} {
		cards := append([]mandate.Mandate{split}, b.beside...)
		for _, o := range split.Grants[0].Opens {
			served := mandate.MoneyOpeningBounded(split, split.Grants[0], o, mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, cards, base)
			decided := mandate.BoundedMoney(cards, withArgs(call, map[string]string{o.Argument: o.Value}), base)
			if served != decided {
				t.Errorf("%s, the %s opening: served bounded %v, decided %v", b.why, o.Value, served, decided)
			}
		}
	}
	// The case the beside read exists for: on its own the split Card runs
	// EUR within, and a second Card opening EUR without within makes it ask.
	notWithin := []mandate.Mandate{split, opened(gateway("b"), false, "EUR")}
	if !mandate.MoneyOpeningBounded(split, split.Grants[0], split.Grants[0].Opens[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, cards, base) ||
		mandate.MoneyOpeningBounded(split, split.Grants[0], split.Grants[0].Opens[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, notWithin, base) {
		t.Error("the EUR opening's read doesn't follow the second Card")
	}
}

// withArgs is r with the call's values for the arguments an opening names.
func withArgs(r mandate.Request, args map[string]string) mandate.Request {
	r.ClassArgs = args
	return r
}
