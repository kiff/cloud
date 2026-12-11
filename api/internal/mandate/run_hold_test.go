package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// runHeld is a refund its run asked KIFF to hold (the gateway's KIFF-Hold).
func runHeld(amount int64) mandate.Request {
	req := refund(amount)
	req.OwnerAsk, req.OwnerAskWhy = mandate.OwnerAskRunRecord, "this call waits for the owner's approval"
	return req
}

func stopCard(id, policy string) mandate.Mandate {
	m := homeCard(id, 50000, 500000)
	m.OnExceed = policy
	return m
}

// Invariant: a call its run asked KIFF to hold (run_record) always comes back to the owner with its reason, on a Card that comes home, on one set to "it stops", and on one made before the policy (read as "it stops"): it's never sent on its own and never refused for the hold alone. The hold only ever adds an ask: a breach of the Card's own on the same call still refuses on a Card set to "it stops", and no other owner ask comes home there.
// Category: authority
// Attack: a run keeps a post to someone outside because another call in it didn't go through; on a Card set to "it stops", the post is refused and silently dropped, or a runtime uses the hold to turn the Card's own "it stops" into an ask it can get approved
// Refused: the kept post is held for the owner with run_record on every Card policy and nothing is drawn; a call that also breaks the Card's own limit, or that asks with another code, is refused on a Card set to "it stops" and holds nothing
func TestARunsHeldPostComesHomeOnACardSetToStop(t *testing.T) {
	ctx := context.Background()
	for _, policy := range []string{mandate.OnExceedOwner, mandate.OnExceedRefuse, ""} {
		r := newRig(t, stopCard("card-s", policy))
		d, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
		if err != nil {
			t.Fatal(err)
		}
		if d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == "" {
			t.Fatalf("policy %q: the run's held post: %+v", policy, d)
		}
		e, _ := r.store.Exception(ctx, tenantID, d.ExceptionID)
		if e.Status != mandate.ExceptionHeld || len(e.Breaches) != 1 || e.Breaches[0].OwnerAsk != mandate.OwnerAskRunRecord || e.Request.OwnerAsk != mandate.OwnerAskRunRecord {
			t.Fatalf("policy %q: the hold carries the run's reason: %s %+v", policy, e.Status, e.Breaches)
		}
		if r.used("card-s") != 0 {
			t.Fatalf("policy %q: a held post drew: %d", policy, r.used("card-s"))
		}
	}

	// The Card's own limit on the same call still refuses when it stops.
	r := newRig(t, stopCard("card-s", mandate.OnExceedRefuse))
	if d, _ := r.a.Authorize(ctx, tenantID, "p2", runHeld(60000)); d.Allowed() || d.Outcome != mandate.OutcomePerActionExceeded || d.ExceptionID != "" {
		t.Fatalf("over the Card's own limit on a Card set to stop: %+v", d)
	}
	// Another owner ask is the Card's to stop, as before.
	other := refund(1000)
	other.OwnerAsk, other.OwnerAskWhy = "sealed_money", ownerAskWhy
	if d, _ := r.a.Authorize(ctx, tenantID, "p3", other); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("another owner ask on a Card set to stop: %+v", d)
	}
	// A Card that stops every call of the tool (a count of 0) still refuses
	// the run's post: the hold adds no breach of its own there.
	never := stopCard("card-n", mandate.OnExceedRefuse)
	never.Aggregates = append(never.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay})
	rn := newRig(t, never)
	if d, _ := rn.a.Authorize(ctx, tenantID, "p4", runHeld(1000)); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("a Card that stops every call: %+v", d)
	}
	// Nor when the run's hold comes with values: it never rewords the
	// Card's own breach into its own.
	valued := runHeld(1000)
	valued.OwnerAskValues = map[string]string{"amount": "10.00"}
	if d, _ := rn.a.Authorize(ctx, tenantID, "p5", valued); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("a Card that stops every call, the hold with values: %+v", d)
	}
	for _, rr := range []*rig{r, rn} {
		if es, _ := rr.store.Exceptions(ctx, tenantID, ""); len(es) != 0 {
			t.Fatalf("a refusal held an exception: %+v", es)
		}
	}
}

// Invariant: a run's held post on a Card set to "it stops" that its owner approves is redeemed once, drawn once on the Card; the owner's approval reads as approved, and the next held post asks again.
// Category: authority
// Attack: the owner's yes on a held post is voided by the Card's policy, or reused for the next post
// Refused: the approved retry is allowed once and draws once; its retry draws nothing more; the next post is held again
func TestAnApprovedRunHoldOnACardSetToStopGoesOnce(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, stopCard("card-s", mandate.OnExceedRefuse))
	held, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("held: %+v %v", held, err)
	}
	e, _ := r.store.Exception(ctx, tenantID, held.ExceptionID)
	if _, err := r.store.ApproveOnce(ctx, tenantID, held.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	if p, err := mandate.ReadException(ctx, r.store, e, r.clock); err != nil || p.Status != mandate.ExceptionApproved {
		t.Fatalf("the approval reads as approved: %s %v", p.Status, err)
	}
	if got, _ := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000)); got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("the approved post: %+v", got)
	}
	if got := r.decide("p1", 1000); got.ExceptionID != held.ExceptionID || r.used("card-s") != 1000 {
		t.Fatalf("a redeemed post's retry: %+v, used %d", got, r.used("card-s"))
	}
	if next, _ := r.a.Authorize(ctx, tenantID, "p2", runHeld(1000)); next.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("the next held post asks again: %+v", next)
	}
}

// Invariant: a trial says a run's held post on a Card set to "it stops" would be held for its owner, as a real call would be, and holds nothing.
// Category: authority
// Attack: a trial reports a held post as refused, so the owner's preview disagrees with the live run
// Refused: the trial answers owner_required with no exception; over the Card's own limit it answers the refusal
func TestATrialSaysARunsHeldPostOnACardSetToStopWouldComeHome(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, stopCard("card-s", mandate.OnExceedRefuse))
	d, err := r.a.Trial(ctx, tenantID, "run-1", runHeld(1000))
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID != "" {
		t.Fatalf("the trial: %+v %v", d, err)
	}
	if d, err := r.a.Trial(ctx, tenantID, "run-1", runHeld(60000)); err != nil || d.Outcome != mandate.OutcomePerActionExceeded {
		t.Fatalf("the trial over the Card's own limit: %+v %v", d, err)
	}
	if es, _ := r.store.Exceptions(ctx, tenantID, ""); len(es) != 0 {
		t.Fatalf("a trial held an exception: %+v", es)
	}
}

// Invariant: the owner's yes on a run's held post binds that post: on a Card set to "it stops", it never lets through the same proposal with other arguments or another tool, and never another post.
// Category: authority
// Attack: a run gets one held post approved, then sends another post, or the same proposal with other words or another tool, to ride the yes
// Refused: none of them is allowed or drawn; each other post is held for its own answer
func TestARunHoldsYesBindsTheExactPost(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, stopCard("card-s", mandate.OnExceedRefuse))
	held, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("held: %+v %v", held, err)
	}
	if _, err := r.store.ApproveOnce(ctx, tenantID, held.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	otherWords := runHeld(2000)
	otherTool := runHeld(1000)
	otherTool.Action = "CANCEL_INVOICE"
	for name, req := range map[string]mandate.Request{"other arguments": otherWords, "another tool": otherTool} {
		if d, _ := r.a.Authorize(ctx, tenantID, "p1", req); d.Allowed() {
			t.Fatalf("%s rode the yes: %+v", name, d)
		}
	}
	if d, _ := r.a.Authorize(ctx, tenantID, "p2", runHeld(1000)); d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == held.ExceptionID {
		t.Fatalf("another post rode the yes: %+v", d)
	}
	if r.used("card-s") != 0 {
		t.Fatalf("drawn without the approved post: %d", r.used("card-s"))
	}
}

// Invariant: a run's held post comes back to its owner only: an outside approver can't be named on a Card set to "it stops", and none answers a run's hold on any Card (its count isn't an amount an approver's ceiling covers).
// Category: authority
// Attack: an outside approver's key approves a post its run kept because another call failed
// Refused: the grant is refused on a Card set to stop; on a Card that comes home it doesn't cover the hold and its answer is refused; the hold stays held and nothing is drawn
func TestARunsHeldPostIsTheOwnersAlone(t *testing.T) {
	ctx := context.Background()
	for _, policy := range []string{mandate.OnExceedRefuse, mandate.OnExceedOwner} {
		r := newRig(t, stopCard("card-s", policy))
		r.store.SetApproverPolicy(func(context.Context, string, string) error { return nil })
		d, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("policy %q: held: %+v %v", policy, d, err)
		}
		e, _ := r.store.Exception(ctx, tenantID, d.ExceptionID)
		cards, _ := r.store.ForSubject(ctx, tenantID, e.Subject)
		g := mandate.ApproverGrant{ID: "grant", TenantID: tenantID, Name: "night-shift", Principal: "night-shift", CardID: "card-s", Worker: e.Subject, Action: e.Action, Parameter: "amount_cents", Max: 100000, CreatedBy: "admin", CreatedAt: r.clock, ExpiresAt: r.clock.Add(time.Hour), KeyHash: "fixture-hash"}
		created := r.store.CreateApproverGrant(ctx, g)
		if policy == mandate.OnExceedRefuse && created == nil {
			t.Fatalf("an outside approver was named on a Card set to stop")
		}
		if mandate.ApproverCovers(g, e, cards[0], r.clock) {
			t.Fatalf("policy %q: an outside approver covers the run's hold", policy)
		}
		review := mandate.ExternalReview{State: mandate.ReviewState(e), Card: mandate.ReviewCard(cards[0]), Answer: mandate.ExternalAnswer{GrantID: g.ID, Principal: g.Principal, Decision: "approve", ReasonCode: "fixture_approved", ReviewToken: "bound-review"}}
		if _, err := r.store.AnswerExternal(ctx, tenantID, e.ID, g.ID, review, r.clock); err == nil {
			t.Fatalf("policy %q: an outside approver answered the run's hold", policy)
		}
		if stored, _ := r.store.Exception(ctx, tenantID, e.ID); stored.Status != mandate.ExceptionHeld || r.used("card-s") != 0 {
			t.Fatalf("policy %q: after the outside answer: %s, used %d", policy, stored.Status, r.used("card-s"))
		}
	}
}

// Invariant: without the run's hold, a call on a Card set to "it stops" is decided exactly as before: inside the Card it goes, past it it is refused, and nothing is held.
// Category: authority
// Attack: the run's exception leaks to calls that never asked, turning the Card's own "it stops" into an ask
// Refused: inside the Card the call is allowed and drawn once; over it, per_action_exceeded with no exception
func TestNoRunHoldNoAskOnACardSetToStop(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, stopCard("card-s", mandate.OnExceedRefuse))
	if d := r.decide("p1", 1000); d.Outcome != mandate.OutcomeWithinLimit || r.used("card-s") != 1000 {
		t.Fatalf("inside the Card: %+v, used %d", d, r.used("card-s"))
	}
	if d := r.decide("p2", 60000); d.Outcome != mandate.OutcomePerActionExceeded || d.ExceptionID != "" {
		t.Fatalf("past the Card: %+v", d)
	}
	if es, _ := r.store.Exceptions(ctx, tenantID, ""); len(es) != 0 {
		t.Fatalf("a call without the hold held an exception: %+v", es)
	}
}

// countedCard opens the irreversible class on refunds and counts 10 calls a
// day: a reviewed irreversible call runs within that count (CardsAnswer).
func countedCard(id, policy string) mandate.Mandate {
	m := stopCard(id, policy)
	m.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
	m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay})
	return m
}

func reviewedIrreversible(amount int64) mandate.Request {
	req := refund(amount)
	req.K4, req.Class = true, mandate.ClassIrreversible
	return req
}

// Invariant: a retry never asks less than its hold, whatever its own terms. A call the run held (run_record), retried without the header as a reviewed irreversible call that a counted opening would let through, stays held: the hold's terms, not the retry's, decide whether a count answers it. On a Card set to stop, that retry's own ask stays beside the hold, so it's refused as the first call would be when its own ask stands.
// Category: authority
// Attack: a run gets a post held, then retries it without KIFF-Hold so that its own each-call ask, which a Card's count answers, replaces the hold's, and the post goes with no one's yes
// Refused: the retry stays held under the same exception and nothing is drawn
func TestARetryWithoutTheHoldNeverLetsACountAnswerIt(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, countedCard("card-c", mandate.OnExceedOwner))
	first := reviewedIrreversible(1000)
	first.OwnerAsk, first.OwnerAskWhy = mandate.OwnerAskRunRecord, "this call waits for the owner's approval"
	held, err := r.a.Authorize(ctx, tenantID, "p1", first)
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("held: %+v %v", held, err)
	}
	retry := reviewedIrreversible(1000)
	retry.OwnerAsk, retry.OwnerAskWhy, retry.OwnerAskUnlessCounted = "each_call", "every call of this tool waits for approval", true
	if d, _ := r.a.Authorize(ctx, tenantID, "p1", retry); d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID != held.ExceptionID {
		t.Fatalf("the retry without the hold: %+v", d)
	}
	if r.used("card-c") != 0 {
		t.Fatalf("the retry drew: %d", r.used("card-c"))
	}
	// Without any hold, the same call runs within the Card's count.
	if d, _ := r.a.Authorize(ctx, tenantID, "p2", retry); d.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("a call that never asked the run's hold: %+v", d)
	}
}

// Invariant: beside the run's hold, the call's own ask decides what a Card set to stop does: one a counted opening answers lets the hold come home; one no count answers (its tool's, money's) is refused as without the hold.
// Category: authority
// Attack: the run's hold turns a Card's stop into an ask for a call that asks on its own
// Refused: an own ask no count answers is refused with the hold; one the Card's count answers comes home
func TestTheCallsOwnAskBesideTheHoldDecidesAStopCard(t *testing.T) {
	ctx := context.Background()
	held := func(unlessCounted bool) mandate.Decision {
		t.Helper()
		r := newRig(t, countedCard("card-c", mandate.OnExceedRefuse))
		req := reviewedIrreversible(1000)
		req.OwnerAsk, req.OwnerAskWhy = mandate.OwnerAskRunRecord, "this call waits for the owner's approval"
		req = mandate.WithOwnAsk(req, unlessCounted)
		d, err := r.a.Authorize(ctx, tenantID, "p1", req)
		if err != nil {
			t.Fatal(err)
		}
		if td, err := r.a.Trial(ctx, tenantID, "run-1", req); err != nil || td.Outcome != d.Outcome {
			t.Fatalf("the trial says %+v, the call %+v (%v)", td, d, err)
		}
		return d
	}
	if d := held(true); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("an own ask the count answers: %+v", d)
	}
	if d := held(false); d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired || d.ExceptionID != "" {
		t.Fatalf("an own ask no count answers: %+v", d)
	}
	// WithOwnAsk keeps the stricter terms when given twice.
	for _, order := range [][2]bool{{true, false}, {false, true}} {
		req := mandate.WithOwnAsk(mandate.WithOwnAsk(mandate.Request{}, order[0]), order[1])
		if !req.OwnAsks || req.OwnAsksUnlessCounted {
			t.Fatalf("own asks merged %v: %+v", order, req)
		}
	}
}

// Invariant: a retry of a call its run held keeps every ask the call was held with, and its own ask beside the hold: on a Card set to stop, it's refused whenever the first call, carrying those asks, would have been. A retry that carries the hold alone, of a call held with the hold alone, stays held.
// Category: authority
// Attack: a run gets a post held with its tool's own ask beside the hold, the owner sets the Card to stop, and the run retries with the hold alone, so the hold turns the stop into an ask; or a run gets a post held with the hold alone, then retries without the header with its tool's own code, so the code never decides the stop
// Refused: both retries are refused on the Card set to stop, nothing is drawn, and nothing is allowed
func TestARetryKeepsTheOwnAskBesideTheHold(t *testing.T) {
	ctx := context.Background()
	refused := func(what string, d mandate.Decision, err error) {
		t.Helper()
		if err != nil || d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired {
			t.Fatalf("%s: %+v %v", what, d, err)
		}
	}

	// Held with the tool's own ask beside the hold, on a Card that comes
	// home; its owner then sets the Card to stop.
	r := newRig(t, stopCard("card-s", mandate.OnExceedOwner))
	if held, err := r.a.Authorize(ctx, tenantID, "p1", mandate.WithOwnAsk(runHeld(1000), false)); err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("held: %+v %v", held, err)
	}
	if err := r.store.Issue(ctx, stopCard("card-s", mandate.OnExceedRefuse), "owner@x"); err != nil {
		t.Fatal(err)
	}
	d, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
	refused("a retry with the hold alone, of a call held with its own ask", d, err)
	if r.used("card-s") != 0 {
		t.Fatalf("the retry drew: %d", r.used("card-s"))
	}

	// Held with the hold alone on a Card set to stop: it came home.
	r = newRig(t, stopCard("card-t", mandate.OnExceedRefuse))
	held, err := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000))
	if err != nil || held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("held: %+v %v", held, err)
	}
	if again, _ := r.a.Authorize(ctx, tenantID, "p1", runHeld(1000)); again.Outcome != mandate.OutcomeOwnerRequired || again.ExceptionID != held.ExceptionID {
		t.Fatalf("a retry with the hold alone stays held: %+v", again)
	}
	// Retried without the header, with its tool's own code: that code
	// stays beside the hold, and the Card's stop refuses it.
	own := refund(1000)
	own.OwnerAsk, own.OwnerAskWhy = "each_call", "every call of this tool waits for approval"
	d, err = r.a.Authorize(ctx, tenantID, "p1", own)
	refused("a retry without the header, with its own code", d, err)
	if r.used("card-t") != 0 {
		t.Fatalf("the retry drew: %d", r.used("card-t"))
	}
}
