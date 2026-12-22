package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: "Allow this from now on" is offered on a call that asks only where the Card, changed, would let it go: never
// on a payment with no total of its owner's
// Category: honesty
// Attack: "ask me before every payment" turned, by one tap, into a count of 1 that still asks, so the person believes the
// next one runs; or into money that runs with no total
// Refused: no change is offered on a payment that asks each time, by a count of 0 or under KIFF's ceiling; past the
// person's own day total it is, and it lets that payment go
func TestAllowIsOfferedOnlyWhereItLetsThePaymentGo(t *testing.T) {
	card := func(agg mandate.Aggregate) mandate.Mandate {
		m := bounded("card-ask", 0, 0)
		m.Grants[0].PerAction, m.Aggregates = nil, []mandate.Aggregate{agg}
		return m
	}
	hold := func(m mandate.Mandate, used0 int64) mandate.Exception {
		t.Helper()
		r := moneyAsk(400)
		d, err := mandate.Trial([]mandate.Mandate{m}, r, used(used0), base)
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("not held: %+v %v", d, err)
		}
		return mandate.Exception{Subject: r.Subject, Request: r, Breaches: d.Breaches}
	}
	for name, m := range map[string]mandate.Mandate{
		"each call asks":              card(mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}),
		"KIFF's ceiling and no total": card(mandate.KIFFGuard()),
	} {
		if cards, changes, _, why := mandate.Allow([]mandate.Mandate{m}, hold(m, 0), false, base); why != mandate.AllowNoneNoChange || len(cards) != 0 {
			t.Errorf("%s: offered %+v (%q), want none", name, changes, why)
		}
	}
	day := bounded("card-day", 500, 5000)
	held := hold(day, 4800)
	held.Breaches[0].Used = 4800
	cards, _, _, why := mandate.Allow([]mandate.Mandate{day}, held, false, base)
	if why != "" || len(cards) != 1 {
		t.Fatalf("past the person's day total: none offered (%q)", why)
	}
	if d, err := mandate.Trial(cards, moneyAsk(400), used(4800), base); err != nil || !d.Allowed() {
		t.Errorf("after it: %s %v, want it runs", d.Outcome, err)
	}
}

// Invariant: KIFF puts its ceiling on a Card with no total only where each call is plain work or asks its person first,
// read from the tool's own class
// Category: authority
// Attack: a kind signed in place of a tool's class, or a Card that refuses, bound by KIFF's ceiling alone
// Refused: no ceiling, so the Card needs a total of its owner's; the same write on a Card that comes home gets it
func TestTheCeilingGoesOnlyOnPlainWorkOrCallsThatAsk(t *testing.T) {
	classOf := func(string) string { return mandate.ClassWrite }
	card := func(change func(*mandate.Mandate)) mandate.Mandate {
		m := mandate.Mandate{ID: "c", OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "add_lead"}}}
		change(&m)
		return m
	}
	for name, row := range map[string]struct {
		m    mandate.Mandate
		want bool
	}{
		"a write that comes home":             {card(func(*mandate.Mandate) {}), true},
		"the same kind, signed":               {card(func(m *mandate.Mandate) { m.Grants[0].Kind = mandate.ClassWrite }), true},
		"a write on a Card that refuses":      {card(func(m *mandate.Mandate) { m.OnExceed = mandate.OnExceedRefuse }), false},
		"a kind signed in place of its class": {card(func(m *mandate.Mandate) { m.Grants[0].Kind = mandate.ClassIrreversible }), false},
	} {
		if got := mandate.NeedsGuard(row.m, nil, classOf, base); got != row.want {
			t.Errorf("%s: ceiling %v, want %v", name, got, row.want)
		}
	}
}
