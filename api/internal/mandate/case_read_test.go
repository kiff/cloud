package mandate_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// caseRead is refund(amount) marked as a refund case's own read.
func caseRead(amount int64) mandate.Request {
	r := refund(amount)
	r.CaseRead = true
	return r
}

// Invariant: a refund case's own read is never held for the owner, and never counts toward the Card that would have asked; what refuses still refuses.
// Category: authority
// Attack: a Card that asks before each lookup holds KIFF's own read of the charge, so every refund is refused before it is decided; or the exemption lets through what a Card set to stop refuses
// Refused: the case read is allowed with its reason and draws nothing on the asking Card; the same call unmarked is held; on a Card set to stop it is refused
func TestACaseReadIsNeverHeldButStillRefused(t *testing.T) {
	r := newRig(t, askCard(0))
	if d := r.decide("p1", 1000); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("an unmarked call on a Card that asks each call: %+v", d)
	}
	d, err := r.a.Authorize(context.Background(), tenantID, "p2", caseRead(1000))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed() || d.Reason != mandate.ReasonCaseReadUnasked {
		t.Fatalf("the case read: %+v", d)
	}
	if n := r.used("card-ask"); n != 0 {
		t.Fatalf("the case read was drawn on the Card that would have asked: %d", n)
	}
	// The next unmarked call still asks: the case read opened nothing.
	if d := r.decide("p3", 1000); d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("the next call: %+v", d)
	}

	// A Card set to stop refuses the case read as it refuses any call.
	stop := askCard(0)
	stop.OnExceed = mandate.OnExceedRefuse
	s := newRig(t, stop)
	got, err := s.a.Authorize(context.Background(), tenantID, "q1", caseRead(1000))
	if err != nil {
		t.Fatal(err)
	}
	if got.Allowed() || got.Outcome == mandate.OutcomeOwnerRequired {
		t.Fatalf("a Card set to stop: %+v", got)
	}

	// Past a Card's per-call cap that asks, still not held, and not drawn there.
	cap := homeCard("card-cap", 500, 5000000)
	c := newRig(t, cap)
	over, err := c.a.Authorize(context.Background(), tenantID, "c1", caseRead(1000))
	if err != nil {
		t.Fatal(err)
	}
	if !over.Allowed() || c.used("card-cap") != 0 {
		t.Fatalf("past a per-call cap that asks: %+v, used %d", over, c.used("card-cap"))
	}
}
