package mandate_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a retry never asks less than its hold. A call held for its owner with an owner ask stays held when a retry of it doesn't carry the ask again (a run's KIFF-Hold sent on the first call only), and once approved it is redeemed once, as asked, never sent as a call that fits the Card. A Card set to refuse still refuses the ask.
// Category: authority
// Attack: a runtime asks KIFF to hold a post, then retries the same call without the header, so it fits the Card's room and goes with no one's yes
// Refused: the unanswered retry is held again under the same exception; the approved one draws once; the next call asks only if it asks
func TestARetryNeverAsksLessThanItsHold(t *testing.T) {
	r := newRig(t, homeCard("card-a", 50000, 500000))
	ctx := context.Background()
	asking := func(id string) mandate.Decision {
		t.Helper()
		req := refund(1000)
		req.OwnerAsk, req.OwnerAskWhy = "run_record", "this call waits for the owner's approval"
		d, err := r.a.Authorize(ctx, tenantID, id, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	held := asking("p1")
	if held.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("the ask: %+v", held)
	}
	// The retry without the ask: still held, the same hold, nothing drawn.
	if again := r.decide("p1", 1000); again.Outcome != mandate.OutcomeOwnerRequired || again.ExceptionID != held.ExceptionID {
		t.Fatalf("a retry without the ask: %+v", again)
	}
	if r.used("card-a") != 0 {
		t.Fatalf("an unanswered hold drew: %d", r.used("card-a"))
	}
	e, _ := r.store.Exception(ctx, tenantID, held.ExceptionID)
	if e.Status != mandate.ExceptionHeld || e.Request.OwnerAsk != "run_record" {
		t.Fatalf("the hold after the retry: %s %q", e.Status, e.Request.OwnerAsk)
	}
	// A retry with another code in its place (an unreviewed call's own) keeps
	// the hold's: what the owner was asked isn't reworded.
	other := refund(1000)
	other.OwnerAsk, other.OwnerAskWhy = "unknown_money", "every call of this tool waits for approval"
	if again, err := r.a.Authorize(ctx, tenantID, "p1", other); err != nil || again.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("a retry with another code: %+v %v", again, err)
	}
	if e, _ := r.store.Exception(ctx, tenantID, held.ExceptionID); e.Request.OwnerAsk != "run_record" || e.Breaches[0].OwnerAsk != "run_record" {
		t.Fatalf("the hold after a retry with another code: %q %+v", e.Request.OwnerAsk, e.Breaches)
	}
	// Approved: the retry without the ask is redeemed once.
	if _, err := r.store.ApproveOnce(ctx, tenantID, held.ExceptionID, "owner@x", r.clock); err != nil {
		t.Fatal(err)
	}
	if got := r.decide("p1", 1000); got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("the approved retry: %+v", got)
	}
	if e, _ := r.store.Exception(ctx, tenantID, held.ExceptionID); e.Status != mandate.ExceptionConsumed {
		t.Fatalf("the approved hold wasn't redeemed: %s", e.Status)
	}
	if r.used("card-a") != 1000 {
		t.Fatalf("the approved call draws once: %d", r.used("card-a"))
	}
	// Its retry gets the same answer and draws nothing more (redeemedDecision).
	if got := r.decide("p1", 1000); got.ExceptionID != held.ExceptionID || r.used("card-a") != 1000 {
		t.Fatalf("a redeemed call's retry: %+v, used %d", got, r.used("card-a"))
	}
	// Another call without the ask fits the Card as before.
	if got := r.decide("p2", 1000); got.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("a call that never asked: %+v", got)
	}

	// A Card set to refuse refuses the ask, and its retry, and holds nothing.
	refuse := homeCard("card-r", 50000, 500000)
	refuse.OnExceed = mandate.OnExceedRefuse
	rr := newRig(t, refuse)
	req := refund(1000)
	req.OwnerAsk = "run_record"
	if got, _ := rr.a.Authorize(ctx, tenantID, "q1", req); got.Allowed() || got.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("a Card set to refuse: %+v", got)
	}
	if es, _ := rr.store.Exceptions(ctx, tenantID, ""); len(es) != 0 {
		t.Fatalf("a refusal held an exception: %+v", es)
	}
}
