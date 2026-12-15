package meter_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
)

// phoneHold makes a line's hold as KIFF's route will: under the account's credit lock.
func (r *browserRig) phoneHold(approval string, made time.Time, credits int64) (meter.PhoneHold, error) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	if err := r.p.LockVoice(r.ctx, tx, r.tenant); err != nil {
		r.t.Fatal(err)
	}
	r.n++
	h := meter.PhoneHold{ID: fmt.Sprintf("ph_%s_%d", r.tenant, r.n), Tenant: r.tenant, Approval: approval, Operation: "op-" + approval,
		PeriodStart: r.from, PeriodEnd: r.to, Made: made, HeldCredits: credits}
	if err := r.p.InsertPhoneHold(r.ctx, tx, h); err != nil {
		return meter.PhoneHold{}, err
	}
	if err := tx.Commit(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	return h, nil
}

// Invariant: a line's hold counts as held while the claim runs, and becomes the charge once, only when the claim succeeds.
// Category: money
// Attack: a claim charged twice, or its credits spent elsewhere while Connect claims
// Refused: nothing; held while open, then one counted run of {L}, and a second settle changes nothing
func TestAPhoneHoldIsChargedOnceWhenTheClaimSucceeds(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h, err := r.phoneHold("apr_1", made, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if tot := r.totals(); tot.Held != 2000 || tot.Credits != 0 {
		t.Fatalf("open: held %d, used %d", tot.Held, tot.Credits)
	}
	got, err := r.p.SettlePhoneHold(r.ctx, r.tenant, h.ID, true, made.Add(time.Second))
	if err != nil || got.Settled == nil || !got.Charged {
		t.Fatalf("settle: %+v %v", got, err)
	}
	if tot := r.totals(); tot.Held != 0 || tot.Credits != 2000 {
		t.Fatalf("claimed: held %d, used %d", tot.Held, tot.Credits)
	}
	again, err := r.p.SettlePhoneHold(r.ctx, r.tenant, h.ID, false, made.Add(2*time.Second))
	if err != nil || !again.Charged {
		t.Fatalf("settled again: %+v %v", again, err)
	}
	if tot := r.totals(); tot.Credits != 2000 {
		t.Fatalf("settled twice: used %d", tot.Credits)
	}
}

// Invariant: a claim Connect refused or failed releases its hold, and nothing is charged.
// Category: money
// Attack: charge a line that was never claimed
// Refused: nothing; the hold is released, no credits are used and none stay held
func TestAPhoneHoldIsReleasedWhenTheClaimFails(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h, err := r.phoneHold("apr_1", made, 2000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.p.SettlePhoneHold(r.ctx, r.tenant, h.ID, false, made.Add(time.Second))
	if err != nil || got.Settled == nil || got.Charged {
		t.Fatalf("release: %+v %v", got, err)
	}
	if tot := r.totals(); tot.Held != 0 || tot.Credits != 0 {
		t.Fatalf("released: held %d, used %d", tot.Held, tot.Credits)
	}
}

// Invariant: one approval holds one line once, and a hold settles only on its own account.
// Category: authority
// Attack: a replayed approval holds twice; another account settles this one's hold
// Refused: the second hold is taken; another account's settle is not found, and nothing settles
func TestOneApprovalHoldsOnceAndSettlesOnlyOnItsAccount(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h, err := r.phoneHold("apr_1", made, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.phoneHold("apr_1", made, 2000); !errors.Is(err, meter.ErrPhoneHoldTaken) {
		t.Fatalf("second hold: %v", err)
	}
	if _, err := r.p.SettlePhoneHold(r.ctx, "someone-else", h.ID, true, made.Add(time.Second)); !errors.Is(err, meter.ErrPhoneHoldNotFound) {
		t.Fatalf("other account: %v", err)
	}
	if tot := r.totals(); tot.Held != 2000 || tot.Credits != 0 {
		t.Fatalf("after: held %d, used %d", tot.Held, tot.Credits)
	}
}

// Invariant: a hold whose claim never settled is released after its bound, never charged.
// Category: money
// Attack: a gateway that stopped mid-claim leaves {L} held for ever, or charged for a line nobody confirmed
// Refused: nothing; the sweep releases it once its bound has passed, and not before
func TestTheSweepReleasesAPhoneHoldThatNeverSettled(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if _, err := r.phoneHold("apr_1", made, 2000); err != nil {
		t.Fatal(err)
	}
	if n, err := r.p.SweepPhoneHolds(r.ctx, made.Add(meter.PhoneHoldBound-time.Second)); err != nil || n != 0 {
		t.Fatalf("early sweep: %d %v", n, err)
	}
	if n, err := r.p.SweepPhoneHolds(r.ctx, made.Add(meter.PhoneHoldBound+time.Second)); err != nil || n < 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if tot := r.totals(); tot.Held != 0 || tot.Credits != 0 {
		t.Fatalf("swept: held %d, used %d", tot.Held, tot.Credits)
	}
}
