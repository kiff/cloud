package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// countedAsk is an irreversible K4 call that asks its owner unless the Cards
// answer it, as KIFF sends a send or a finalise (classInto).
func countedAsk(class string) mandate.Request {
	r := k4Req(class, nil)
	r.OwnerAsk, r.OwnerAskWhy, r.OwnerAskUnlessCounted = "each_call", ownerAskWhy, true
	return r
}

// counting is a Card that opens class for the refund and runs up to n of
// its calls a day on its own.
func counting(id, class string, n int64) mandate.Mandate {
	m := homeCard(id, 50000, 500000)
	m.Grants[0].Opens = []mandate.Opening{{Class: class}}
	m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: n, Window: mandate.WindowCalendarDay})
	return m
}

// Invariant: on K4, an irreversible call runs on its own only within a count the owner set on a Card that opens it; a count alone never answers money.
// Category: authority
<<<<<<< HEAD
// Attack: a send or a finalise on a Card that never opened irreversible, opened it with no count or only KIFF's own ceiling, or only carries it over, hoping to skip the owner; or a money call on a Card that opens it and counts calls but bounds no amount
// Refused: held for the owner each call unless every covering Card opened the class and holds a count of the owner's above 0 for all its calls; past the count, outside the Card; unopened, category_closed; money with no amount bound is held each call
=======
// Attack: a send or a finalise on a Card that never opened irreversible, opened it with no count or only KIFF's own ceiling, or only carries it over, hoping to skip the owner; or a money call on a Card that opens and counts it
// Refused: held for the owner each call unless every covering Card opened the class and holds a count of the owner's above 0 for all its calls; past the count, outside the Card; unopened, category_closed; money is held each call whatever the Card says
>>>>>>> origin/main
func TestAnIrreversibleCallRunsWithinTheCountOfACardThatOpensIt(t *testing.T) {
	trial := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	ten := counting("card-10", "irreversible", 10)
	if d := trial([]mandate.Mandate{ten}, countedAsk("irreversible"), 0); !d.Allowed() {
		t.Errorf("opened and counted, inside the count: %+v", d)
	}
	if d := trial([]mandate.Mandate{ten}, countedAsk("irreversible"), 10); d.Allowed() || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("opened and counted, past the count: %+v", d)
	}

	asks := func(name string, ms []mandate.Mandate, r mandate.Request) {
		t.Helper()
		if d := trial(ms, r, 0); d.Outcome != mandate.OutcomeOwnerRequired || d.Reason == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	noCount := homeCard("card-n", 50000, 500000)
	noCount.Grants[0].Opens = []mandate.Opening{{Class: "irreversible"}}
	asks("opened, no count", []mandate.Mandate{noCount}, countedAsk("irreversible"))
	asks("opened, a count of 0", []mandate.Mandate{counting("card-0", "irreversible", 0)}, countedAsk("irreversible"))
	perValue := counting("card-p", "irreversible", 10)
	perValue.Aggregates[len(perValue.Aggregates)-1].Quantity.Per = "invoice"
	asks("opened, a count per invoice", []mandate.Mandate{perValue}, countedAsk("irreversible"))
	asks("one of two Cards counts", []mandate.Mandate{ten, noCount}, countedAsk("irreversible"))
	// KIFF's own ceiling is never the owner's count: alone, it answers nothing.
	guardOnly := homeCard("card-g", 50000, 500000)
	guardOnly.Grants[0].Opens = []mandate.Opening{{Class: "irreversible"}}
	guardOnly.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: mandate.GuardLimit, Window: mandate.WindowCalendarDay, Origin: mandate.OriginGuard}}
	asks("opened, only KIFF's own ceiling counts", []mandate.Mandate{guardOnly}, countedAsk("irreversible"))
	// Beside a count the owner set, the guard changes nothing: the owner's count answers.
	both := counting("card-b", "irreversible", 10)
	both.Aggregates = append(both.Aggregates, guardOnly.Aggregates[0])
	if d := trial([]mandate.Mandate{both}, countedAsk("irreversible"), 0); !d.Allowed() {
		t.Errorf("the owner's count beside KIFF's ceiling: %+v", d)
	}
	notAnswered := countedAsk("irreversible")
	notAnswered.OwnerAskUnlessCounted = false
	asks("an ask the Cards don't answer", []mandate.Mandate{ten}, notAnswered)
	offK4 := countedAsk("irreversible")
	offK4.K4 = false
	asks("off K4", []mandate.Mandate{ten}, offK4)
	// Money isn't answered by a call count: it needs its amount bounded too (TestAMoneyCallRunsWithinTheBoundsOfACardThatOpensIt).
	countedMoney := counting("card-m", "money", 10)
	countedMoney.Grants[0].PerAction = nil
	asks("money, opened and counted with no per-action amount", []mandate.Mandate{countedMoney}, countedAsk("money"))

	// Carried over, not opened: it isn't refused, and it still asks.
	old := homeCard("card-old", 50000, 500000)
	old.Aggregates = append(old.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay})
	old.RevisedAt = base.Add(-time.Hour)
	carried := countedAsk("irreversible")
	carried.ClassBy, carried.UniversalSince = mandate.ClassByUnknown, base
	asks("carried over", []mandate.Mandate{old}, carried)

	// Not opened at all: refused, as before.
	if d := trial([]mandate.Mandate{homeCard("card-c", 50000, 500000)}, countedAsk("irreversible"), 0); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("not opened: %+v", d)
	}
}

// Authorize answers the same: inside the count it draws, and the call past
// it is held for the owner.
func TestAuthorizeRunsAnIrreversibleCallWithinTheCardsCount(t *testing.T) {
	r := newRig(t, counting("card-2", "irreversible", 2))
	for i, want := range []bool{true, true, false} {
		d, err := r.a.Authorize(t.Context(), tenantID, "p-send-"+string(rune('a'+i)), countedAsk("irreversible"))
		if err != nil || d.Allowed() != want {
			t.Fatalf("call %d: %+v %v", i+1, d, err)
		}
		if !want && d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("past the count: %+v", d)
		}
	}
}
