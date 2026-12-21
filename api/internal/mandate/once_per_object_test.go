package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a money call of a tool acting on one existing object runs within its Cards when it is capped per call and
// counted once per object, for ever, on a Card that refuses past it: each call is capped and can't repeat on its
// object, so the count bounds how many run, as an owner's total does
// Category: authority
// Attack: a second refund of one charge; or a count that doesn't count this very call (another argument, a figure over
// 1, a window, a Card that asks past it or is out of force, the call not declaring or naming the object), or no object
// read from KIFF's tool data, hoping it stands as the bound
// Refused: the second refund on a charge is refused at the count; every other shape leaves the call held for its owner
func TestARefundCappedAndOncePerChargeRunsWithinItsCards(t *testing.T) {
	trial := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	capped := bounded("card-cap", 500, 0)
	capped.Aggregates = nil
	once := func() mandate.Mandate {
		m := bounded("card-once", 0, 0)
		m.Grants[0].PerAction = nil
		m.OnExceed = mandate.OnExceedRefuse
		m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"}, Limit: 1, Window: mandate.WindowLifetime}}
		return m
	}
	refund := func() mandate.Request {
		r := moneyAsk(400)
		r.Resources = map[string]string{"charge": "ch_1"}
		r.Declares = map[string]bool{"charge": true}
		r.ObjectArg = "charge"
		return r
	}
	if d := trial([]mandate.Mandate{capped, once()}, refund(), 0); !d.Allowed() {
		t.Fatalf("€4, capped at €5, once per charge: %s (%s), want it runs", d.Outcome, d.Reason)
	}
	if d := trial([]mandate.Mandate{capped, once()}, refund(), 1); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("a second refund on the charge: %s (%s), want refused at the count", d.Outcome, d.Reason)
	}
	// The cap and the count on one refusing Card, as 06 writes it.
	one := once()
	one.Grants[0].PerAction = capped.Grants[0].PerAction
	if d := trial([]mandate.Mandate{one}, refund(), 0); !d.Allowed() {
		t.Fatalf("cap and count on one Card: %s (%s)", d.Outcome, d.Reason)
	}

	for name, c := range map[string]struct {
		card func(*mandate.Mandate)
		call func(*mandate.Request)
	}{
		"no per-object count":       {card: func(m *mandate.Mandate) { m.Aggregates = nil }},
		"no object from tool data":  {call: func(r *mandate.Request) { r.ObjectArg = "" }},
		"a count per another item":  {card: func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Per = "reason" }},
		"a count of 2":              {card: func(m *mandate.Mandate) { m.Aggregates[0].Limit = 2 }},
		"a count a day":             {card: func(m *mandate.Mandate) { m.Aggregates[0].Window = mandate.WindowCalendarDay }},
		"KIFF's guard":              {card: func(m *mandate.Mandate) { m.Aggregates[0].Origin = mandate.OriginGuard }},
		"a Card that asks past it":  {card: func(m *mandate.Mandate) { m.OnExceed = mandate.OnExceedOwner }},
		"a Card out of force":       {card: func(m *mandate.Mandate) { m.ValidUntil = base.Add(-time.Minute) }},
		"the object not declared":   {call: func(r *mandate.Request) { r.Declares = map[string]bool{"note": true} }},
		"no object named":           {call: func(r *mandate.Request) { r.Resources = nil }},
		"a count of another action": {card: func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{"payout"} }},
	} {
		m, r := once(), refund()
		if c.card != nil {
			c.card(&m)
		}
		if c.call != nil {
			c.call(&r)
		}
		if d := trial([]mandate.Mandate{capped, m}, r, 0); d.Allowed() {
			t.Errorf("%s: the refund ran on its own, want it held", name)
		}
	}
}
