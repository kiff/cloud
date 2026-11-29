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
	if err := s.Hold(ctx, c.Tenant, c.CaseID, 1, "exc_1"); err != nil {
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
