package purchase

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakePull map[string]Pulled

func (f fakePull) Pull(_ context.Context, sub Submission) (Pulled, error) {
	p, ok := f[sub.Assignment]
	if !ok {
		return Pulled{}, errors.New("planque didn't answer")
	}
	return p, nil
}

// A pay is submitted once, by its lease's holder, while it executes.
func TestAPayIsSubmittedOnceByItsHolder(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_sub", "ic_sub")
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_other", "g1", "as1"); !errors.Is(err, ErrNotExecuting) {
		t.Errorf("another holder: %v", err)
	}
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_sub", "g1", "as1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_sub", "g1", "as2"); !errors.Is(err, ErrNotExecuting) {
		t.Errorf("a second submission: %v", err)
	}
	subs, err := s.Submissions(ctx, 10)
	if err != nil || len(subs) != 1 || subs[0].Assignment != "as1" || subs[0].Grant != "g1" || subs[0].Holder != "exe_pc_sub" {
		t.Fatalf("submissions: %+v %v", subs, err)
	}
}

// The pulled claim against Stripe's money: ordered only with money; not
// ordered (or the issuer's check) only with none; anything else waits, then
// goes to unknown, where the owner is asked.
func TestTheReconcilerJudgesThePullAgainstTheMoney(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		id           string
		pulled       *Pulled
		money        bool
		first, after Verdict
		state, ended string
	}{
		{"pc_r_ordered", &Pulled{Outcome: "ordered", Last4: "1234", OrderRef: "PL-1"}, true, VerdictOrdered, "", StateDone, ""},
		{"pc_r_notord", &Pulled{Outcome: "not_ordered"}, false, VerdictNotOrdered, "", StateNotBought, ""},
		{"pc_r_issuer", &Pulled{Outcome: "issuer_check"}, false, VerdictNotOrdered, "", StateNotBought, EndedIssuerCheck},
		{"pc_r_step", &Pulled{Outcome: "not_ordered", Ended: "checkout_changed"}, false, VerdictNotOrdered, "", StateNotBought, "checkout_changed"},
		{"pc_r_step_money", &Pulled{Outcome: "not_ordered", Ended: "checkout_changed"}, true, VerdictWait, VerdictAsk, StateUnknown, ""},
		{"pc_r_saysord_nomoney", &Pulled{Outcome: "ordered"}, false, VerdictWait, VerdictAsk, StateUnknown, ""},
		{"pc_r_saysnot_money", &Pulled{Outcome: "not_ordered"}, true, VerdictWait, VerdictAsk, StateUnknown, ""},
		{"pc_r_submitted", &Pulled{Outcome: "submitted"}, false, VerdictWait, VerdictAsk, StateUnknown, ""},
		{"pc_r_silent", nil, false, VerdictWait, VerdictAsk, StateUnknown, ""},
	} {
		t.Run(c.id, func(t *testing.T) {
			s, now := testStore(t)
			cs := executing(t, s, c.id, "ic_"+c.id)
			if c.money {
				if got := s.Authorize(ctx, auth("iauth_"+c.id, "ic_"+c.id, 8570)); !got.Approved {
					t.Fatalf("authorization %+v", got)
				}
			}
			if err := s.Submitted(ctx, cs.Tenant, cs.CaseID, 1, "exe_"+c.id, "g1", "as1"); err != nil {
				t.Fatal(err)
			}
			pull := fakePull{}
			if c.pulled != nil {
				pull["as1"] = *c.pulled
			}
			r := &Reconciler{Store: s, Pull: pull, Wait: 10 * time.Minute}
			if moved, err := r.Run(ctx); err != nil || moved[c.first] != 1 || len(moved) != 1 {
				t.Fatalf("first run: %v %v", moved, err)
			}
			if c.after != "" {
				if row, _ := s.Get(ctx, cs.Tenant, cs.CaseID, 1); row.State != StateExecuting {
					t.Fatalf("within the wait: %s", row.State)
				}
				*now = now.Add(10 * time.Minute)
				if moved, err := r.Run(ctx); err != nil || moved[c.after] != 1 || len(moved) != 1 {
					t.Fatalf("past the wait: %v %v", moved, err)
				}
			}
			row, _ := s.Get(ctx, cs.Tenant, cs.CaseID, 1)
			if row.State != c.state || row.Ended != c.ended {
				t.Errorf("%s/%s, want %s/%s", row.State, row.Ended, c.state, c.ended)
			}
			if subs, _ := s.Submissions(ctx, 10); len(subs) != 0 {
				t.Errorf("still to pull: %+v", subs)
			}
		})
	}
}

// A case's owner approval is its hold's, when the owner decided it; none
// when Card limits did.
func TestACasesOwnerApproval(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := newCase(t, "pc_appr")
	d := open(t, s, c)
	if err := s.Hold(ctx, c.Tenant, c.CaseID, 1, "exc_1", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, d, owner); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OwnerApproval(ctx, c.Tenant, c.CaseID, 1); err != nil || got != "exc_1" {
		t.Errorf("the owner's: %q %v", got, err)
	}
	l := newCase(t, "pc_limits")
	if err := s.Decide(ctx, l.Tenant, l.CaseID, 1, open(t, s, l), Decision{By: ByCardLimits, Card: l.Card}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.OwnerApproval(ctx, l.Tenant, l.CaseID, 1); err != nil || got != "" {
		t.Errorf("Card limits: %q %v", got, err)
	}
}

// A submitted pay outlives its case's lease: the sweep leaves it to reconciliation, so a pay submitted late in its
// validity and settled after it ends as the order it was, never unknown. A case never submitted is swept as before.
// Category: money
// Attack: a pay submitted 13 minutes after approval and captured by the shop ends unknown, and the owner is asked
// about a purchase that went through
func TestASubmittedPayOutlivesItsLeaseUntilItsSettled(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	paid := executing(t, s, "pc_late_paid", "ic_late_paid")
	idle := executing(t, s, "pc_late_idle", "ic_late_idle")
	*now = now.Add(13 * time.Minute)
	if a := s.Authorize(ctx, auth("iauth_late", "ic_late_paid", 8570)); !a.Approved {
		t.Fatalf("authorization: %+v", a)
	}
	if err := s.Submitted(ctx, paid.Tenant, paid.CaseID, 1, "exe_pc_late_paid", "g1", "as1"); err != nil {
		t.Fatal(err)
	}
	payMinted(t, s, idle.Tenant, "exe_pc_late_idle", true)
	// Past valid_until (15 minutes after approval): only the case never submitted is swept.
	*now = now.Add(4 * time.Minute)
	if n, err := s.SweepLeases(ctx); err != nil || n != 1 {
		t.Fatalf("swept %d %v", n, err)
	}
	if row, _ := s.Get(ctx, idle.Tenant, idle.CaseID, 1); row.State != StateUnknown {
		t.Fatalf("the case never submitted: %s", row.State)
	}
	// The gateway's pull, after the lease: ordered, with the money.
	sub, err := s.Submission(ctx, paid.Tenant, paid.CaseID, 1, "exe_pc_late_paid", "as1")
	if err != nil {
		t.Fatalf("the submission after the lease: %v", err)
	}
	if v, err := (&Reconciler{Store: s, Wait: 15 * time.Minute}).Settle(ctx, sub, Pulled{Outcome: "ordered", Last4: "1234", OrderRef: "PL-7"}); err != nil || v != VerdictOrdered {
		t.Fatalf("settled: %s %v", v, err)
	}
	if row, _ := s.Get(ctx, paid.Tenant, paid.CaseID, 1); row.State != StateDone || row.Outcome != OutcomeOrdered {
		t.Fatalf("the paid case: %s/%s", row.State, row.Outcome)
	}
}

// A submitted pay nobody pulls again (the gateway's timers lost to a restart) is taken up by KIFF's own pass, as the
// API runs them: past valid_until the sweep leaves it, and past the pay's wait the pass, which pulls nothing, asks
// the owner.
// Category: money
// Attack: a submitted pay nobody pulls holds its room and its card with no end
func TestASubmittedPayNobodyPullsIsAskedAboutByKIFFsOwnPass(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_nopull", "ic_nopull")
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_nopull", "g1", "as1"); err != nil {
		t.Fatal(err)
	}
	own := &Reconciler{Store: s, Pull: fakePull{}, Wait: 15 * time.Minute}
	pass := func() map[Verdict]int {
		t.Helper()
		if _, err := s.SweepLeases(ctx); err != nil {
			t.Fatal(err)
		}
		moved, err := own.Run(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return moved
	}
	*now = now.Add(14 * time.Minute)
	if moved := pass(); moved[VerdictWait] != 1 || len(moved) != 1 {
		t.Fatalf("within the wait: %v", moved)
	}
	// Past valid_until and the pay's wait: asked, not swept.
	*now = now.Add(2 * time.Minute)
	if moved := pass(); moved[VerdictAsk] != 1 || len(moved) != 1 {
		t.Fatalf("past the wait: %v", moved)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.State != StateUnknown {
		t.Fatalf("asked: %s", row.State)
	}
}

// Ordered with a money exception (a capture above what was authorized) finishes ordered: the order happened, and the
// exception pauses the Card's buying until the owner resumes it.
// Category: money
// Attack: an over-captured order is left executing, or finishes as if its money were in order and the Card buys on
func TestAnOrderWithAMoneyExceptionEndsOrderedWithTheCardPaused(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_overcap", "ic_overcap")
	if a := s.Authorize(ctx, auth("iauth_overcap", "ic_overcap", 8570)); !a.Approved {
		t.Fatalf("authorization: %+v", a)
	}
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, "exe_pc_overcap", "g1", "as1"); err != nil {
		t.Fatal(err)
	}
	money, err := s.RecordMoney(ctx, MoneyEvent{EventID: "evt_overcap", Account: "acct_acme", Card: "ic_overcap", Kind: EventCapture, Authorization: "iauth_overcap", Amount: 9900})
	if err != nil || !money.Exception || money.Money != MoneyOverCapture {
		t.Fatalf("the over-capture: %+v %v", money, err)
	}
	r := &Reconciler{Store: s, Pull: fakePull{"as1": {Outcome: "ordered", Last4: "1234", OrderRef: "PL-9"}}, Wait: 15 * time.Minute}
	if moved, err := r.Run(ctx); err != nil || moved[VerdictOrdered] != 1 {
		t.Fatalf("settled: %v %v", moved, err)
	}
	if row, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); row.State != StateDone || row.Outcome != OutcomeOrdered {
		t.Fatalf("the case: %s/%s", row.State, row.Outcome)
	}
	if p, err := s.PausedCard(ctx, c.Tenant, c.Card.ID); err != nil || p.Reason != MoneyOverCapture || p.CaseID != c.CaseID {
		t.Fatalf("the Card: %+v %v", p, err)
	}
}

// EndedOf reads the step a case keeps while its latest version is not bought,
// and nothing for a case it doesn't hold.
func TestEndedOfReadsANotBoughtCasesStep(t *testing.T) {
	ctx := context.Background()
	s, _ := testStore(t)
	cs := executing(t, s, "pc_e_step", "ic_pc_e_step")
	if err := s.Submitted(ctx, cs.Tenant, cs.CaseID, 1, "exe_pc_e_step", "g1", "as1"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.EndedOf(ctx, cs.Tenant, cs.CaseID); err != nil || got != "" {
		t.Fatalf("executing: %q %v", got, err)
	}
	r := &Reconciler{Store: s, Pull: fakePull{"as1": {Outcome: "not_ordered", Ended: "checkout_differs"}}, Wait: 10 * time.Minute}
	if moved, err := r.Run(ctx); err != nil || moved[VerdictNotOrdered] != 1 {
		t.Fatalf("run: %v %v", moved, err)
	}
	if got, err := s.EndedOf(ctx, cs.Tenant, cs.CaseID); err != nil || got != "checkout_differs" {
		t.Fatalf("not bought: %q %v", got, err)
	}
	if got, err := s.EndedOf(ctx, "t_other", cs.CaseID); err != nil || got != "" {
		t.Fatalf("another account: %q %v", got, err)
	}
	if got, err := s.EndedOf(ctx, cs.Tenant, "pc_none"); err != nil || got != "" {
		t.Fatalf("no case: %q %v", got, err)
	}
}
