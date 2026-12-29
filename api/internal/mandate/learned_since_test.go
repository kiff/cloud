package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
)

// newerCall is a call of a tool that's of class now, and was of these before.
func newerCall(class string, was ...contract.ClassSpan) mandate.Request {
	r := k4Req(class, nil)
	r.ClassWas = was
	r.AmountArg, r.AmountUnit = "amount_cents", "EUR"
	return r
}

// Invariant: a tool that KIFF comes to know better asks on a Card that opened it as what KIFF took it for when it was signed: it's never
// refused for the newer word, and never runs on it, whatever the Card counts
// Category: authority
// Attack: a Card signed when KIFF knew already (its page said closed), one that opened another thing or one value alone, a tool that
// was a plain change, a list that's missing, a payment whose figure nobody can read, a Card that refuses past its limits: each turned
// into a question, or run
// Refused: each stays closed as it is today, and what asks runs by no count
func TestAToolKnownBetterSinceAsksOnTheCardsSignedBefore(t *testing.T) {
	learned := base.Add(-time.Hour)
	until := func(class string, at time.Time) contract.ClassSpan {
		return contract.ClassSpan{Class: class, Until: at}
	}
	card := func(signed time.Time, os ...mandate.Opening) mandate.Mandate {
		m := spendMandate(500000)
		m.OnExceed, m.SignedAt = mandate.OnExceedOwner, signed
		m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 50, Window: mandate.WindowCalendarDay})
		m.Grants[0].Opens = os
		return m
	}
	before, after := learned.Add(-time.Hour), learned.Add(time.Minute)
	whole := func(class string) mandate.Opening { return mandate.Opening{Class: class} }
	irr, del, money := mandate.ClassIrreversible, mandate.ClassDelete, mandate.ClassMoney
	nofigure := newerCall(money, until(irr, learned))
	nofigure.AmountUnit = ""
	row := newerCall(money, until(irr, learned))
	row.AmountArg, row.AmountUnit, row.FigureArg, row.FigureCurrency = "", "", "amount", "EUR"
	refuses := card(before, whole(irr))
	refuses.OnExceed = mandate.OnExceedRefuse
	twice := []contract.ClassSpan{until(irr, learned), {Class: del, From: learned, Until: learned.Add(30 * time.Minute)}}
	for name, c := range map[string]struct {
		card mandate.Mandate
		call mandate.Request
		want mandate.Outcome
	}{
		"now it deletes":                                 {card(before, whole(irr)), newerCall(del, until(irr, learned)), mandate.OutcomeOwnerRequired},
		"now it moves money, with its figure":            {card(before, whole(irr)), newerCall(money, until(irr, learned)), mandate.OutcomeOwnerRequired},
		"its figure by a reviewed row":                   {card(before, whole(irr)), row, mandate.OutcomeOwnerRequired},
		"from a delete to money":                         {card(before, whole(del)), newerCall(money, until(del, learned)), mandate.OutcomeOwnerRequired},
		"changed twice since":                            {card(before, whole(irr)), newerCall(money, twice...), mandate.OutcomeOwnerRequired},
		"signed between the two, as the first":           {card(after, whole(irr)), newerCall(money, twice...), mandate.OutcomeCategoryClosed},
		"signed between the two, as the second":          {card(after, whole(del)), newerCall(money, twice...), mandate.OutcomeOwnerRequired},
		"signed when KIFF knew":                          {card(after, whole(irr)), newerCall(del, until(irr, learned)), mandate.OutcomeCategoryClosed},
		"nobody knows when it was signed":                {card(time.Time{}, whole(irr)), newerCall(del, until(irr, learned)), mandate.OutcomeCategoryClosed},
		"nothing kept of the tool":                       {card(before, whole(irr)), newerCall(del), mandate.OutcomeCategoryClosed},
		"nothing opened":                                 {card(before), newerCall(del, until(irr, learned)), mandate.OutcomeCategoryClosed},
		"one value opened":                               {card(before, mandate.Opening{Class: irr, Argument: "op", Value: "send"}), newerCall(del, until(irr, learned)), mandate.OutcomeCategoryClosed},
		"it was a plain change":                          {card(before, whole(irr)), newerCall(del, until("write", learned)), mandate.OutcomeCategoryClosed},
		"a payment with no figure":                       {card(before, whole(irr)), nofigure, mandate.OutcomeCategoryClosed},
		"a Card that refuses":                            {refuses, newerCall(del, until(irr, learned)), mandate.OutcomeLimitReached},
		"opened as what it is, too":                      {card(before, whole(irr), whole(del)), newerCall(del, until(irr, learned)), mandate.OutcomeWithinLimit},
		"a call it takes for what it took it for before": {card(before, whole(irr)), newerCall(irr, until(del, learned)), mandate.OutcomeWithinLimit},
	} {
		c.call.OwnerAskUnlessCounted = true
		d, err := mandate.Trial([]mandate.Mandate{c.card}, c.call, used(0), base)
		if err != nil || d.Outcome != c.want {
			t.Errorf("%s: %s (%s) %v, want %s", name, d.Outcome, d.Reason, err, c.want)
		}
	}
}

// Invariant: a yes to a call of a tool that's known better since is a yes to that call: the next asks again, nothing on the Card
// changes, no wider Card is offered from it, and the Card signed anew decides from then on
// Category: authority
// Attack: one yes lets the next call go, or KIFF offers to allow it from now on
// Refused: the next call is held, with no such offer
func TestAYesToAToolKnownBetterSinceIsForOneCall(t *testing.T) {
	m := homeCard("card-a", 50000, 500000)
	m.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
	r := newRig(t, m) // signed at r.clock
	learned := r.clock.Add(time.Minute)
	r.clock = r.clock.Add(time.Hour)
	decide := func(id string) mandate.Decision {
		t.Helper()
		q := refund(100)
		q.K4, q.Class, q.ClassWas = true, mandate.ClassDelete, []contract.ClassSpan{{Class: mandate.ClassIrreversible, Until: learned}}
		d, err := r.a.Authorize(context.Background(), tenantID, id, q)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	first := decide("p1")
	if first.Outcome != mandate.OutcomeOwnerRequired || first.ExceptionID == "" {
		t.Fatalf("it asks: %+v", first)
	}
	e, err := r.store.Exception(context.Background(), tenantID, first.ExceptionID)
	if err != nil || !e.Request.LearnedSince || e.Request.Class != mandate.ClassDelete {
		t.Fatalf("the hold says what was learned: %+v %v", e.Request, err)
	}
	ms, err := r.store.ForSubject(context.Background(), tenantID, "agent://refund-agent")
	if err != nil {
		t.Fatal(err)
	}
	// Nor where the call came as one that a count may answer, on a class that one answers, over a figure of the Card's: raised, the
	// figure would let it go, and the Card doesn't open what it is.
	over := e
	over.Request.Class, over.Request.OwnerAskUnlessCounted = mandate.ClassMoney, true
	over.Breaches = append([]mandate.Breach{{MandateID: "card-a", Outcome: mandate.OutcomePerActionExceeded, Quantity: amountQ, Limit: 50000, Draw: 60000}}, e.Breaches...)
	for name, h := range map[string]mandate.Exception{"as it's held": e, "over a figure, with a count that may answer": over} {
		if cards, _, _, why := mandate.Allow(ms, h, false, r.clock); why == "" {
			t.Errorf("%s: allowed from now on: %+v", name, cards)
		}
	}
	if _, err := r.store.ApproveOnce(context.Background(), tenantID, first.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	if d := decide("p1"); d.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("on its yes: %+v", d)
	}
	if d := decide("p2"); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Errorf("the next one: %+v", d)
	}
	// Signed again, now that KIFF knows, with the same words: its page says that it's closed.
	if err := r.store.Issue(context.Background(), m, "owner@x"); err != nil {
		t.Fatal(err)
	}
	if d := decide("p3"); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("signed since, as before: %+v", d)
	}
	m.Grants[0].Opens = append(m.Grants[0].Opens, mandate.Opening{Class: mandate.ClassDelete})
	if err := r.store.Issue(context.Background(), m, "owner@x"); err != nil {
		t.Fatal(err)
	}
	if d := decide("p4"); d.Outcome != mandate.OutcomeWithinLimit {
		t.Errorf("signed as what it is: %+v", d)
	}
}
