package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

const ownerAskWhy = "this tool moves money on a connection whose key KIFF holds, so every call waits for approval"

func (r *rig) decideAsking(proposalID string, amount int64) mandate.Decision {
	r.t.Helper()
	req := refund(amount)
	req.OwnerAsk, req.OwnerAskWhy = "sealed_money", ownerAskWhy
	d, err := r.a.Authorize(context.Background(), tenantID, proposalID, req)
	if err != nil {
		r.t.Fatalf("authorize %s: %v", proposalID, err)
	}
	return d
}

// Invariant: a request that asks its owner (the gateway's kiff_owner_ask, sent for a money tool on a connection where KIFF holds the key) is held for the owner on every call, however much room the Card has; approving it approves that one call, drawn on the Card's real totals; a Card set to refuse refuses it.
// Category: authority
// Attack: send a small refund through a sealed money tool, well inside the Card, hoping the Card's room lets it through without a person; or reuse one approval for the next call
// Refused: each call is held as owner_required with the gateway's reason; an approved one draws once on the Card and the next is held again; a Card set to refuse refuses it and holds nothing
func TestAnOwnerAskHoldsEveryCallWhateverTheCardsRoom(t *testing.T) {
	r := newRig(t, homeCard("card-a", 50000, 500000))
	if d := r.decide("p0", 1000); d.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("without the ask, the Card allows it: %+v", d)
	}
	d := r.decideAsking("p1", 1000)
	if d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == "" {
		t.Fatalf("an owner ask is held for the owner: %+v", d)
	}
	e, _ := r.store.Exception(context.Background(), tenantID, d.ExceptionID)
	if len(e.Breaches) != 1 || e.Breaches[0].Reason != ownerAskWhy || e.Breaches[0].OwnerAsk != "sealed_money" || !e.CanApproveOnce() {
		t.Fatalf("the hold names the reason and can be approved once: %+v", e.Breaches)
	}
	if r.used("card-a") != 1000 {
		t.Fatalf("only the allowed call drew: %d", r.used("card-a"))
	}
	if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	if got := r.decideAsking("p1", 1000); got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("the approved call: %+v", got)
	}
	if r.used("card-a") != 2000 {
		t.Fatalf("the approved call draws on the Card: %d", r.used("card-a"))
	}
	if next := r.decideAsking("p2", 1000); next.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("the next call asks again: %+v", next)
	}

	// Over the Card too: both are on the hold, the limit and the ask.
	over := r.decideAsking("p3", 150000)
	oe, _ := r.store.Exception(context.Background(), tenantID, over.ExceptionID)
	if over.Outcome != mandate.OutcomeOwnerRequired || len(oe.Breaches) != 2 {
		t.Fatalf("over the Card and asking: %+v %+v", over, oe.Breaches)
	}

	refuse := homeCard("card-r", 50000, 500000)
	refuse.OnExceed = mandate.OnExceedRefuse
	rr := newRig(t, refuse)
	if got := rr.decideAsking("q1", 1000); got.Allowed() || got.Outcome != mandate.OutcomeLimitReached || got.Reason != ownerAskWhy {
		t.Fatalf("a Card set to refuse refuses it: %+v", got)
	}
	if es, _ := rr.store.Exceptions(context.Background(), tenantID, ""); len(es) != 0 {
		t.Fatalf("a refusal held an exception: %+v", es)
	}
}

// A trial of a request that asks its owner says it would be held, as a
// real call is.
func TestATrialOfAnOwnerAskWouldBeHeld(t *testing.T) {
	req := refund(1000)
	req.OwnerAsk, req.OwnerAskWhy = "sealed_money", ownerAskWhy
	d, err := mandate.Trial([]mandate.Mandate{homeCard("card-a", 50000, 500000)}, req, used(0), base)
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired || len(d.Breaches) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if d, _ := mandate.Trial([]mandate.Mandate{homeCard("card-a", 50000, 500000)}, refund(1000), used(0), base); !d.Allowed() {
		t.Fatalf("without the ask: %+v", d)
	}
}

// An invoice's ask carries what the gateway read of the invoice, so the hold
// says what leaves. On a Card that already asks each call (a count of 0),
// that Card's own breach carries the ask and its values: the owner reads the
// invoice whichever way the Card asks.
func TestAnInvoiceAskWordsTheHoldEvenOnACardThatAsksEachCall(t *testing.T) {
	asksEach := homeCard("card-0", 50000, 500000)
	asksEach.Aggregates = append(asksEach.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay})
	values := map[string]string{"number": "F-1", "client": "Acme", "amount": "120.00", "currency": "EUR"}
	for _, m := range []mandate.Mandate{homeCard("card-a", 50000, 500000), asksEach} {
		r := newRig(t, m)
		req := refund(1000)
		req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskValues = "invoice_finalise", "Finalise invoice F-1 to Acme? 120.00 EUR.", values
		d, err := r.a.Authorize(context.Background(), tenantID, "p-"+m.ID, req)
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("%s: %+v %v", m.ID, d, err)
		}
		e, _ := r.store.Exception(context.Background(), tenantID, d.ExceptionID)
		asked := 0
		for _, b := range e.Breaches {
			if b.OwnerAsk == "invoice_finalise" && b.OwnerAskValues["number"] == "F-1" && b.Reason == req.OwnerAskWhy {
				asked++
			}
		}
		if asked != 1 {
			t.Fatalf("%s: one breach carries the invoice's ask: %+v", m.ID, e.Breaches)
		}
	}
}

// Invariant: an owner's answer to an invoice's ask applies only to the facts it showed.
// Category: authority
// Attack: hold a finalise at €100, edit the draft to €10,000, and retry once the owner approves "€100"
// Refused: the retry with other values ends as ask_changed, unsent, for good; the same values are approved as asked
func TestAnAnswerAppliesOnlyToTheInvoiceTheOwnerWasShown(t *testing.T) {
	asked := map[string]string{"number": "F-1", "client": "Acme", "amount": "100.00", "currency": "EUR"}
	edited := map[string]string{"number": "F-1", "client": "Acme", "amount": "10000.00", "currency": "EUR"}
	call := func(r *rig, id string, v map[string]string) mandate.Decision {
		req := refund(1000)
		req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskValues = "invoice_finalise", "Finalise?", v
		d, err := r.a.Authorize(context.Background(), tenantID, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		name  string
		retry map[string]string
		want  mandate.Outcome
	}{{"as asked", asked, mandate.OutcomeWithinLimit}, {"edited", edited, mandate.OutcomeAskChanged}} {
		r := newRig(t, homeCard("card-a", 50000, 500000))
		d := call(r, "p1", asked)
		if d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("%s: held: %+v", c.name, d)
		}
		if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
			t.Fatal(err)
		}
		if got := call(r, "p1", c.retry); got.Outcome != c.want {
			t.Fatalf("%s: the approved retry: %+v", c.name, got)
		}
		if c.want == mandate.OutcomeAskChanged {
			// For good: neither the old facts nor the new ones send it now.
			for _, v := range []map[string]string{asked, edited} {
				if got := call(r, "p1", v); got.Outcome != mandate.OutcomeAskChanged {
					t.Fatalf("a later retry: %+v", got)
				}
			}
			if r.used("card-a") != 0 {
				t.Fatalf("an ask that changed drew: %d", r.used("card-a"))
			}
		}
	}
	// A hold still waiting voids too: an answer is never given to facts it didn't show.
	r := newRig(t, homeCard("card-a", 50000, 500000))
	call(r, "p2", asked)
	if got := call(r, "p2", edited); got.Outcome != mandate.OutcomeAskChanged {
		t.Fatalf("a held call whose invoice changed: %+v", got)
	}
}

// Invariant: a yes to a mail holds for whom it named
// Category: authority
// Attack: "To: me" is approved, and the connection's address is another by the time the mail goes; or it's fixed no more
// Refused: the call ends unsent, for good, and its owner is asked anew; one that names the same people, in any order, goes. A hold
// that named nobody, as before they were said, is answered as it was
func TestAYesToAMailHoldsForWhomItNamed(t *testing.T) {
	me, both := []string{"me@shop.example"}, []string{"me@shop.example", "ana@shop.example"}
	for name, c := range map[string]struct {
		asked, now []string
		want       mandate.Outcome
	}{
		"the same":                   {me, me, mandate.OutcomeWithinLimit},
		"the same two, turned round": {both, []string{both[1], both[0]}, mandate.OutcomeWithinLimit},
		"somebody else":              {me, []string{"eve@else.example"}, mandate.OutcomeAskChanged},
		"one more":                   {me, both, mandate.OutcomeAskChanged},
		"one fewer":                  {both, me, mandate.OutcomeAskChanged},
		"nobody said any more":       {me, nil, mandate.OutcomeAskChanged},
		"named nobody":               {nil, me, mandate.OutcomeWithinLimit},
	} {
		for _, approved := range []bool{true, false} {
			r := newRig(t, homeCard("card-a", 50000, 500000))
			req := refund(1000)
			req.OwnerAsk, req.OwnerAskWhy, req.ReachesOnly = "each_call", "Send?", c.asked
			d, err := r.a.Authorize(context.Background(), tenantID, "p1", req)
			if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
				t.Fatalf("%s: held: %+v %v", name, d, err)
			}
			want := c.want
			if approved {
				if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
					t.Fatal(err)
				}
			} else if want == mandate.OutcomeWithinLimit {
				want = mandate.OutcomeOwnerRequired // still waiting
			}
			req.ReachesOnly = c.now
			if got, _ := r.a.Authorize(context.Background(), tenantID, "p1", req); got.Outcome != want {
				t.Errorf("%s, approved %v: %+v, want %s", name, approved, got, want)
			}
		}
	}
}

// Each fact the ask shows voids an answer when it changes: the number, the
// total, the currency, the client, and for a send its recipient.
func TestEachFactOfAnInvoiceAskVoidsTheAnswerWhenItChanges(t *testing.T) {
	asked := map[string]string{"number": "F-1", "client": "Acme", "amount": "100.00", "currency": "EUR", "recipients": "a@acme.example"}
	for _, key := range []string{"number", "client", "amount", "currency", "recipients"} {
		r := newRig(t, homeCard("card-a", 50000, 500000))
		req := refund(1000)
		req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskValues = "invoice_send", "Send?", asked
		d, _ := r.a.Authorize(context.Background(), tenantID, "p-"+key, req)
		if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
			t.Fatal(err)
		}
		changed := map[string]string{}
		for k, v := range asked {
			changed[k] = v
		}
		changed[key] += "x"
		req.OwnerAskValues = changed
		if got, _ := r.a.Authorize(context.Background(), tenantID, "p-"+key, req); got.Outcome != mandate.OutcomeAskChanged {
			t.Fatalf("%s changed after the approval: %+v", key, got)
		}
	}
}

// Invariant: a call refused before it could be sent leaves no hold that can lead to nothing.
// Category: authority
// Attack: none; an approved send whose second read is refused would otherwise stay in Needs you until it expired
// Refused: the refusal closes the call's hold (held or approved) with its reason, draws nothing, and holds nothing for a call that had none
func TestARefusalBeforeSendClosesTheCallsHold(t *testing.T) {
	values := map[string]string{"client": "Acme", "amount": "1.00", "currency": "EUR"}
	call := func(r *rig, id, refused string) mandate.Decision {
		req := refund(1000)
		req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskValues, req.RefusedBeforeSend = "invoice_send", "Send?", values, refused
		d, err := r.a.Authorize(context.Background(), tenantID, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, approve := range []bool{false, true} {
		r := newRig(t, homeCard("card-a", 50000, 500000))
		d := call(r, "p1", "")
		if approve {
			if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
				t.Fatal(err)
			}
		}
		if got := call(r, "p1", "invoice_recipient_not_on_file"); got.Outcome != mandate.OutcomeRefusedBeforeSend {
			t.Fatalf("approved %v: the refused retry: %+v", approve, got)
		}
		e, _ := r.store.Exception(context.Background(), tenantID, d.ExceptionID)
		if e.Status != mandate.ExceptionInvalidated || e.Reason != mandate.ReasonRefusedBeforeSend || r.used("card-a") != 0 {
			t.Fatalf("approved %v: the hold after the refusal: %+v, drew %d", approve, e, r.used("card-a"))
		}
	}
	// A call refused with no hold of its own: nothing is held.
	r := newRig(t, homeCard("card-a", 50000, 500000))
	if got := call(r, "p2", "invoice_unread"); got.Outcome != mandate.OutcomeRefusedBeforeSend {
		t.Fatalf("a refusal with no hold: %+v", got)
	}
	if es, _ := r.store.Exceptions(context.Background(), tenantID, ""); len(es) != 0 {
		t.Fatalf("a refusal held something: %+v", es)
	}
}

// refundCards is Coach's shape for a money tool: a Card set to refuse with
// the ceilings (each call and a day's total), and a Card that comes home,
// asking the owner each call (a count of 0 a day).
func refundCards(perAction, day int64) (ceilings, asks mandate.Mandate) {
	ceilings = homeCard("card-ceilings", perAction, day)
	ceilings.OnExceed = mandate.OnExceedRefuse
	asks = homeCard("card-asks", perAction, day)
	asks.Aggregates = append(asks.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay})
	return ceilings, asks
}

func (r *rig) decideAskingCode(proposalID, code string, amount int64) mandate.Decision {
	r.t.Helper()
	req := refund(amount)
	req.OwnerAsk, req.OwnerAskWhy = code, "this refund names no request: it goes to you"
	d, err := r.a.Authorize(context.Background(), tenantID, proposalID, req)
	if err != nil {
		r.t.Fatalf("authorize %s: %v", proposalID, err)
	}
	return d
}

// Invariant: a refund that asks its owner (no request named, or a second
// refund on a charge), under its Cards' ceilings, is held for the owner when
// a Card covering it comes home, even beside a Card set to refuse that holds
// the ceilings. The refuse Card's own figures still refuse what goes past
// them, an approval never escapes them, and with no Card coming home for
// the call (none, one out of force, or one for another action) the refuse
// Card still refuses the ask.
// Category: money
// Attack: none from outside; a person asks a taf in its chat for a €20 refund
// under every ceiling, and the refuse Card turned the owner's ask into a
// refusal worded as a spent limit, so no refund was ever asked of the owner
// Refused: past €204 a call or €408 a day, refused; an approved refund whose
// day total was spent since, refused at its redeem
func TestAnOwnerAskBesideARefuseCardIsHeldByTheCardThatComesHome(t *testing.T) {
	for _, code := range []string{"no_request_id", "second_refund"} {
		ceilings, asks := refundCards(20400, 40800)
		r := newRig(t, ceilings, asks)
		d := r.decideAskingCode("p1-"+code, code, 2000)
		if d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == "" {
			t.Fatalf("%s under the ceilings: %+v; want held for the owner", code, d)
		}
		e, _ := r.store.Exception(context.Background(), tenantID, d.ExceptionID)
		if !e.CanApproveOnce() {
			t.Fatalf("%s: the hold can't be approved once: %+v", code, e.Breaches)
		}
		for _, b := range e.Breaches {
			if b.MandateID == "card-ceilings" {
				t.Errorf("%s: the refuse Card carries the ask: %+v", code, b)
			}
		}
		if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
			t.Fatal(err)
		}
		if got := r.decideAskingCode("p1-"+code, code, 2000); !got.Allowed() {
			t.Fatalf("%s approved once: %+v", code, got)
		}
		// Past the ceiling a call: refused, never held.
		if got := r.decideAskingCode("p2-"+code, code, 25000); got.Allowed() || got.Outcome == mandate.OutcomeOwnerRequired {
			t.Errorf("%s past €204: %+v; want refused", code, got)
		}
	}

	// An approval never escapes the day's ceiling: approved while there was
	// room, redeemed once two other approved refunds spent it.
	ceilings, asks := refundCards(20400, 40800)
	r := newRig(t, ceilings, asks)
	small := r.decideAskingCode("s1", "no_request_id", 2000)
	if small.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("the small refund: %+v", small)
	}
	if _, err := r.store.ApproveOnce(context.Background(), tenantID, small.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"big1", "big2"} {
		d := r.decideAskingCode(p, "no_request_id", 20400)
		if d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("%s: %+v", p, d)
		}
		if _, err := r.store.ApproveOnce(context.Background(), tenantID, d.ExceptionID, "owner@x", r.clock); err != nil {
			t.Fatal(err)
		}
		if got := r.decideAskingCode(p, "no_request_id", 20400); !got.Allowed() {
			t.Fatalf("%s approved: %+v", p, got)
		}
	}
	if got := r.decideAskingCode("s1", "no_request_id", 2000); got.Allowed() || got.Outcome == mandate.OutcomeOwnerRequired {
		t.Errorf("an approval redeemed past the day's ceiling: %+v; want refused", got)
	}

	// No Card comes home for this call: the refuse Card still refuses the ask.
	expired := func() mandate.Mandate {
		_, a := refundCards(20400, 40800)
		a.ValidFrom, a.ValidUntil = base.Add(-48*time.Hour), base.Add(-time.Hour)
		return a
	}
	other := func() mandate.Mandate {
		_, a := refundCards(20400, 40800)
		a.Grants[0].Action = "REFUND_SUBSCRIPTION"
		return a
	}
	for name, a := range map[string]*mandate.Mandate{"no Card comes home": nil, "the asking Card's time is over": ptr(expired()), "the asking Card is for another action": ptr(other())} {
		c, _ := refundCards(20400, 40800)
		cards := []mandate.Mandate{c}
		if a != nil {
			cards = append(cards, *a)
		}
		rr := newRig(t, cards...)
		if got := rr.decideAskingCode("q-"+name, "no_request_id", 2000); got.Allowed() || got.Outcome != mandate.OutcomeLimitReached {
			t.Errorf("%s: %+v; want the refuse Card's refusal", name, got)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// Invariant: only a Card in force for this very call takes the owner's ask
// from a Card set to refuse beside it. A Card that comes home but is out of
// force, or covers another action, leaves the ask on the refuse Card, which
// refuses it, even when the Cards handed in weren't filtered first.
// Category: money
// Attack: a Card that comes home, expired or drafted for another action,
// left beside the ceilings so a refund the refuse Card would refuse is held
// for an approval instead
// Refused: the refuse Card carries the ask whenever no Card in force for
// the call comes home
func TestOnlyACardInForceForTheCallTakesTheAskFromTheRefuseCard(t *testing.T) {
	req := refund(2000)
	req.OwnerAsk, req.OwnerAskWhy = "no_request_id", "this refund names no request: it goes to you"
	ceilings, asks := refundCards(20400, 40800)
	expired := asks
	expired.ValidFrom, expired.ValidUntil = base.Add(-48*time.Hour), base.Add(-time.Hour)
	other := asks
	other.Grants = append([]mandate.Grant(nil), asks.Grants...)
	other.Grants[0].Action = "REFUND_SUBSCRIPTION"
	for _, c := range []struct {
		name       string
		home       mandate.Mandate
		refuseAsks bool
	}{
		{"in force for the call", asks, false},
		{"out of force", expired, true},
		{"for another action", other, true},
	} {
		bs := mandate.WithOwnerAskForTest(nil, []mandate.Mandate{ceilings, c.home}, req, base)
		got := false
		for _, b := range bs {
			if b.MandateID == ceilings.ID && b.OwnerAsk == "no_request_id" {
				got = true
			}
		}
		if got != c.refuseAsks {
			t.Errorf("home Card %s: the refuse Card carries the ask %v, want %v: %+v", c.name, got, c.refuseAsks, bs)
		}
	}
}
