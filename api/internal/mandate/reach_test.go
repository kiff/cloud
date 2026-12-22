package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: who a call reaches decides it whatever its class: one that can reach someone no covering Card binds asks its
// owner, or is refused where no Card asks, on a tool a person signed as a write or a read as on one that can't be undone
// Category: authority
// Attack: a person signs "create event" as a write, or a mail tool nobody reviewed as a read, and the taf invites or
// writes to anyone, under the Card's count, KIFF's ceiling, or a run's hold
// Refused: held on a Card that asks, refused on one that refuses; bound by the Card's own addresses, or by someone who
// wrote in, it runs; and a signed write that reaches no one runs as before
func TestWhoACallReachesDecidesWhateverItsClass(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	card := func(onExceed string, change ...func(*mandate.Mandate)) mandate.Mandate {
		m := mandate.Mandate{ID: "c1", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: onExceed,
			ValidFrom: now.Add(-48 * time.Hour), ValidUntil: now.Add(48 * time.Hour),
			Grants:     []mandate.Grant{{Action: "create_event", Kind: "write", KindFrom: "person", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}}}
		for _, f := range change {
			f(&m)
		}
		return m
	}
	listed := func(m *mandate.Mandate) {
		m.Grants[0].Resources = &mandate.ResourceScope{Parameter: "guest", Values: []string{"ana@example.com"}}
	}
	ceiling := func(m *mandate.Mandate) { m.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()} }
	call := func(class string, change ...func(*mandate.Request)) mandate.Request {
		r := mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "create_event", K4: true, Class: class,
			ReachesUnbound: true, ReachesBy: "guest", Resources: map[string]string{"guest": "ana@example.com"}}
		if class == mandate.ClassIrreversible {
			r.OwnerAsk, r.OwnerAskUnlessCounted = "each_call", true
		}
		for _, f := range change {
			f(&r)
		}
		return r
	}
	noOne := func(r *mandate.Request) { r.ReachesUnbound, r.ReachesBy = false, "" }
	wrote := func(at time.Time) func(*mandate.Request) {
		return func(r *mandate.Request) { noOne(r); r.RecipientChecked, r.RecipientWroteAt = true, at }
	}
	const runs, asks, refused = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired, mandate.OutcomeLimitReached
	for _, class := range []string{"write", "read", mandate.ClassIrreversible} {
		for name, row := range map[string]struct {
			card mandate.Mandate
			req  mandate.Request
			want mandate.Outcome
		}{
			"a guest no Card names":                        {card(mandate.OnExceedOwner), call(class), asks},
			"the same, on a Card that refuses":             {card(mandate.OnExceedRefuse), call(class), refused},
			"the guest the Card lists":                     {card(mandate.OnExceedOwner, listed), call(class), runs},
			"reaches no one":                               {card(mandate.OnExceedOwner), call(class, noOne), runs},
			"someone who wrote in today":                   {card(mandate.OnExceedOwner), call(class, wrote(now.Add(-time.Hour))), runs},
			"someone who never wrote":                      {card(mandate.OnExceedOwner), call(class, wrote(time.Time{})), asks},
			"someone who never wrote, a Card that refuses": {card(mandate.OnExceedRefuse), call(class, wrote(time.Time{})), mandate.OutcomeRecipientUnbound},
			"under KIFF's ceiling alone":                   {card(mandate.OnExceedOwner, ceiling), call(class), asks},
		} {
			d, err := mandate.Trial([]mandate.Mandate{row.card}, row.req, used(0), now)
			if err != nil || d.Outcome != row.want {
				t.Errorf("%s, %s: %s (%s) %v, want %s", class, name, d.Outcome, d.Reason, err, row.want)
			}
		}
	}

	// A run's hold only ever adds an ask: on a Card that refuses, the call is refused as it would be without it.
	held := call("write", func(r *mandate.Request) { r.OwnerAsk = mandate.OwnerAskRunRecord })
	if d, err := mandate.Trial([]mandate.Mandate{card(mandate.OnExceedRefuse)}, held, used(0), now); err != nil || d.Outcome != refused {
		t.Errorf("under a run's hold, on a Card that refuses: %s %v, want refused", d.Outcome, err)
	}
	// Two Cards cover it: each must bind who.
	both := []mandate.Mandate{card(mandate.OnExceedOwner, listed), card(mandate.OnExceedOwner, func(m *mandate.Mandate) { m.ID = "c2" })}
	if d, err := mandate.Trial(both, call("write"), used(0), now); err != nil || d.Outcome != asks {
		t.Errorf("bound by one of two Cards: %s %v, want asked", d.Outcome, err)
	}
}

// Invariant: a tool that's a write only because the person said so asks each call until they give it a number
// Category: authority
// Attack: a tool that posts where others read, marked harmless with no number, runs all day under KIFF's ceiling; or a
// total of KIFF's, of 0, or of another action is taken as their number
// Refused: each call asks on each of those; within a number of theirs, on this Card or one beside it, it runs
func TestAToolThePersonCalledHarmlessAsksWithNoNumber(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	card := func(id string, totals ...mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Aggregates: totals,
			Grants: []mandate.Grant{{Action: "post_reply", Kind: "write", KindFrom: "person"}, {Action: "add_note"}}}
	}
	count := func(limit int64, change ...func(*mandate.Aggregate)) mandate.Aggregate {
		a := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: limit, Window: mandate.WindowCalendarDay}
		for _, f := range change {
			f(&a)
		}
		return a
	}
	forNotes := func(a *mandate.Aggregate) { a.Quantity.Actions = []string{"add_note"} }
	const runs, asks = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired
	for name, row := range map[string]struct {
		cards  []mandate.Mandate
		unsaid bool
		want   mandate.Outcome
	}{
		"KIFF's ceiling alone":                 {[]mandate.Mandate{card("c1", mandate.KIFFGuard())}, true, asks},
		"a number for another action":          {[]mandate.Mandate{card("c1", mandate.KIFFGuard(), count(5, forNotes))}, true, asks},
		"their own five a day":                 {[]mandate.Mandate{card("c1", count(5))}, true, runs},
		"their five a day on a Card beside it": {[]mandate.Mandate{card("c1", mandate.KIFFGuard()), card("c2", count(5))}, true, runs},
		"a write by its own class, no number":  {[]mandate.Mandate{card("c1", mandate.KIFFGuard())}, false, runs},
		"each call asks, said as a count of 0": {[]mandate.Mandate{card("c1", count(0))}, true, asks},
	} {
		req := mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "post_reply", K4: true, Class: "write", ReachUnsaid: row.unsaid}
		d, err := mandate.Trial(row.cards, req, used(0), now)
		if err != nil || d.Outcome != row.want {
			t.Errorf("%s: %s (%s) %v, want %s", name, d.Outcome, d.Reason, err, row.want)
		}
	}
}
