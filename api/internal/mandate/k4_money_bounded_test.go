package mandate_test

import (
	"sync"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// moneyAsk is a money K4 call of amount cents that asks its owner unless its
// Cards answer it, as KIFF sends a money call no tool code asks for
// (classInto).
func moneyAsk(cents int64) mandate.Request {
	r := countedAsk("money")
	r.Parameters = map[string]int64{"amount_cents": cents}
	return r
}

// bounded is a Card that opens money for the refund, runs up to perAction a
// refund on its own and up to day a day, and holds what's outside it for its
// owner.
func bounded(id string, perAction, day int64) mandate.Mandate {
	m := homeCard(id, perAction, day)
	m.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
	return m
}

// Invariant: on K4, a money call runs on its own exactly when every covering Card in force opened money for it and
// bounds it as the owner signed: a per-action limit on the amount the call carries, and a total of the owner's over a
// window that counts it; over the per-action amount, or past the total, it is outside the Card, held or refused as
// the Card says
// Category: authority
// Attack: a refund on a Card that opened money with no per-action limit, only a call count, only KIFF's own ceiling,
// a total per item, or no amount on the call; or one Card of two unbounded; or a tool whose own code asks (a key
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
	uncountable := moneyAsk(400)
	uncountable.Uncountable = map[string]bool{"amount_cents": true}
	if d := trial([]mandate.Mandate{five}, uncountable, 0); d.Allowed() {
		t.Errorf("an amount that can't be counted: %+v", d)
	}
	asks("one of two Cards unbounded", []mandate.Mandate{five, noPerAction}, moneyAsk(400))
	for _, code := range []string{"sealed_money", "each_call", "second_refund", "no_request_id", "run_record"} {
		toolAsks := moneyAsk(400)
		toolAsks.OwnerAsk, toolAsks.OwnerAskUnlessCounted = code, false
		asks("the tool's own ask, "+code, []mandate.Mandate{five}, toolAsks)
	}
	offK4 := moneyAsk(400)
	offK4.K4 = false
	asks("off K4", []mandate.Mandate{five}, offK4)

	// Not opened: refused, as before.
	if d := trial([]mandate.Mandate{homeCard("card-x", 500, 5000)}, moneyAsk(400), 0); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("not opened: %+v", d)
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
