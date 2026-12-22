package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a money call's bounds are read as the decision reads them: the per-call cap and the owner's total may sit on
// different Cards read beside each other, every grant of the action opens money under within, and a Card signed before
// within is bounded once signed again
// Category: authority
// Attack: a served gate that says "asks" where the decision runs the call within its figures, or "limits" where it doesn't
// Refused: MoneyBounded holds only with a cap and a total counting the action, from Cards of the same reader in force, each
// grant opening money under within, or with a total in the amount signed as enough; assumeWithin answers the re-sign question alone
func TestAMoneyCallsBoundsAreReadAcrossTheCardsBesideIt(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}
	grant := func(within bool, caps bool) mandate.Grant {
		g := mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: within}}}
		if caps {
			g.PerAction = cap500
		}
		return g
	}
	card := func(id string, g mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", Environment: "prod",
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	bounded := func(c mandate.Mandate, beside []mandate.Mandate, assume bool) bool {
		return mandate.MoneyBounded(c, c.Grants[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, beside, now, assume)
	}

	whole := card("c", grant(true, true), daySum)
	if !bounded(whole, nil, false) {
		t.Fatal("a Card with within, a cap and a total isn't bounded")
	}
	before := card("c", grant(false, true), daySum)
	if bounded(before, nil, false) || !bounded(before, nil, true) {
		t.Fatal("a Card signed before within: bounded only once signed again")
	}
	if !bounded(card("c", grant(true, false), daySum), nil, true) || bounded(card("c", grant(true, false), daySum), nil, false) || bounded(card("c", grant(true, true)), nil, true) {
		t.Fatal("a cap alone bounds the call, or a total alone never does once signed again")
	}

	// The cap on one Card, the total on another read beside it.
	capOnly := card("c", grant(true, true))
	totalCard := card("d", grant(true, false), daySum)
	if !bounded(capOnly, []mandate.Mandate{capOnly, totalCard}, false) {
		t.Fatal("a rule written as two Cards isn't read as one")
	}
	for name, change := range map[string]func(*mandate.Mandate){
		"another subject":     func(m *mandate.Mandate) { m.Subject = "agent://b" },
		"another environment": func(m *mandate.Mandate) { m.Environment = "test" },
		"out of force":        func(m *mandate.Mandate) { m.ValidUntil = now.Add(-time.Minute) },
		"a total for others": func(m *mandate.Mandate) {
			m.Aggregates[0].Quantity.Actions = []string{"payout"}
			m.Grants = append(m.Grants, mandate.Grant{Action: "payout"})
		},
		"signed before within":  func(m *mandate.Mandate) { m.Grants[0].Opens[0].Within = false },
		"no money opened there": func(m *mandate.Mandate) { m.Grants[0].Opens = nil },
	} {
		d := card("d", grant(true, false), daySum)
		change(&d)
		if bounded(capOnly, []mandate.Mandate{d}, false) {
			t.Errorf("%s: the other Card bounded the call", name)
		}
	}
	// Signed again under within, a pair signed before it is bounded.
	oldCap, oldTotal := card("c", grant(false, true)), card("d", grant(false, false), daySum)
	if bounded(oldCap, []mandate.Mandate{oldTotal}, false) || !bounded(oldCap, []mandate.Mandate{oldTotal}, true) {
		t.Fatal("a pair signed before within: bounded only once signed again")
	}
}

// Invariant: a covering Card that doesn't open money makes the served gate say each call asks only when it covers every
// state the grant covers, as grantsFor applies it; a narrower one leaves the calls in other states to run within
// Category: authority
// Attack: a state-scoped Card without within makes the grant read "Each call asks you first", while a call in another state
// runs within the other Card's signed figures without asking: the Card promises a check KIFF doesn't make
// Refused: MoneyBounded ignores, for opening, a covering grant whose states don't include every state of the grant read
func TestAStateScopedCardMakesEveryCallAskOnlyWhereItCoversEveryState(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	cap500 := []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}
	daySum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}
	card := func(id string, within bool, states []string, aggs ...mandate.Aggregate) mandate.Mandate {
		g := mandate.Grant{Action: "refund", EntityStates: states, PerAction: cap500, Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: within}}}
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", Environment: "prod",
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{g}, Aggregates: aggs}
	}
	bounded := func(c mandate.Mandate, beside ...mandate.Mandate) bool {
		return mandate.MoneyBounded(c, c.Grants[0], mandate.Amount{Arg: "amount_cents", Unit: "EUR"}, beside, now, false)
	}
	for _, c := range []struct {
		why     string
		grant   []string
		beside  []string
		bounded bool
	}{
		{"a narrower Card leaves other states within", nil, []string{"OPEN"}, true},
		{"a Card for every state asks every call", nil, nil, false},
		{"a Card for each of the grant's states", []string{"open"}, []string{"OPEN", "closed"}, false},
		{"a Card for only some of the grant's states", []string{"open", "disputed"}, []string{"open"}, true},
	} {
		if got := bounded(card("c", true, c.grant, daySum), card("d", false, c.beside)); got != c.bounded {
			t.Errorf("%s: bounded %v, want %v", c.why, got, c.bounded)
		}
	}
	// Card A, state-scoped with no within, beside Card B, within and bounded for every state: B is bounded, and A's own
	// grant still asks, as it did read alone.
	a, b := card("a", false, []string{"open"}), card("b", true, nil, daySum)
	if !bounded(b, a, b) || bounded(a, a, b) {
		t.Errorf("A beside B: B bounded %v, A bounded %v; want true, false", bounded(b, a, b), bounded(a, a, b))
	}
}
