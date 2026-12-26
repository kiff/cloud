package purchase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// letGoOn has a person who read every charge resume.
func letGoOn(t *testing.T, s *Store, tenant, card string) {
	t.Helper()
	x, err := s.OpenExceptions(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	seen := []string{}
	for _, c := range x {
		seen = append(seen, c.ID)
	}
	if err := s.ResumeSeen(t.Context(), tenant, card, seen); err != nil {
		t.Fatal(err)
	}
}

// Invariant: money taken for a purchase that was over is said of that purchase, told once, and only its person's yes, given
// after reading it, has the Card buy by itself again
// Category: money, truth
// Attack: the pay goes on reading as one where nothing was paid; a charge that comes as its person resumes is let go on unread;
// a resume ends the stop its owner made; or money given back still reads as taken
// Refused: each
func TestAChargeAfterAPurchasesEndIsSaidToldAndResumedFrom(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	over := executing(t, s, "pc_over", "ic_over")
	if err := s.Finish(ctx, over.Tenant, over.CaseID, 1, "exe_pc_over", OutcomeNotOrdered, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeSeen(ctx, over.Tenant, over.Card.ID, nil); !errors.Is(err, ErrNotPaused) {
		t.Fatalf("a Card nothing paused: %v", err)
	}
	pay := func() PayStatus {
		t.Helper()
		st, err := PayOutcomes{Tools: fakeTools{"p1": {Status: tooloutcome.RefusedByTool, RefusedBy: "connection", Code: "checkout_changed"}}, Cases: caseNamed{s, over.CaseID}}.Pay(ctx, over.Tenant, "p1")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := pay(); st.Charged != nil {
		t.Fatalf("nothing taken yet: %+v", st.Charged)
	}
	take := func(id, kind string, amount int64) {
		t.Helper()
		if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: id, Account: "acct_acme", Card: "ic_over", Kind: kind, Amount: amount, Currency: "eur", MerchantName: "PAPETERIE LUMIERE LYON"}); err != nil {
			t.Fatal(err)
		}
	}
	take("ev_1", EventCapture, 1200)
	if st := pay(); st.Charged == nil || *st.Charged != (tooloutcome.Charge{Amount: 1200, Scale: 2, Currency: "EUR", Shop: over.Merchant.Name}) || st.Status != tooloutcome.RefusedByTool {
		t.Fatalf("what was taken: %+v", st)
	}
	told := func() []UntoldCharge {
		t.Helper()
		x, err := s.UntoldCharges(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	x := told()
	if len(x) != 1 || x[0].Tenant != over.Tenant || x[0].ID != "ev_1" || x[0].Amount != 1200 || x[0].Code != CaptureAfterEnd {
		t.Fatalf("to tell: %+v", x)
	}
	if err := s.ToldCharge(ctx, x[0]); err != nil || len(told()) != 0 {
		t.Fatalf("told twice: %v", err)
	}
	take("ev_2", EventCapture, 300)
	// One that nobody could be told of in a day is answered once more, for KIFF's own log, and never again.
	if never, err := s.NeverTold(ctx); err != nil || len(never) != 0 {
		t.Fatalf("given up at once: %+v %v", never, err)
	}
	*now = now.Add(tellWithin)
	if never, err := s.NeverTold(ctx); err != nil || len(never) != 1 || never[0].ID != "ev_2" || never[0].Tenant != over.Tenant || never[0].Code != CaptureAfterEnd {
		t.Fatalf("never told: %+v %v", never, err)
	}
	if never, err := s.NeverTold(ctx); err != nil || len(never) != 0 {
		t.Fatalf("said twice: %+v %v", never, err)
	}
	if err := s.ResumeSeen(ctx, over.Tenant, over.Card.ID, []string{"ev_1"}); !errors.Is(err, ErrUnseen) {
		t.Fatalf("resumed past one unread: %v", err)
	}
	if p, _ := s.PausedCard(ctx, over.Tenant, over.Card.ID); p.Reason == "" {
		t.Fatal("the pause went")
	}
	letGoOn(t, s, over.Tenant, over.Card.ID)
	if p, _ := s.PausedCard(ctx, over.Tenant, over.Card.ID); p != (Paused{}) {
		t.Fatalf("still paused: %+v", p)
	}
	// What was taken is still said, whoever resumed; and given back whole, it isn't.
	if st := pay(); st.Charged == nil || st.Charged.Amount != 1500 {
		t.Fatalf("after the resume: %+v", st.Charged)
	}
	take("ev_3", EventRefund, 1500)
	take("ev_2", EventCapture, 300)
	if p, _ := s.PausedCard(ctx, over.Tenant, over.Card.ID); p != (Paused{}) {
		t.Fatalf("money given back, or a charge told again, paused it: %+v", p)
	}
	if st := pay(); st.Charged != nil {
		t.Fatalf("given back: %+v", st.Charged)
	}
	if err := s.StopAlone(ctx, over.Tenant, over.Card.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeSeen(ctx, over.Tenant, over.Card.ID, nil); !errors.Is(err, ErrNotPaused) {
		t.Fatalf("their own stop ended by it: %v", err)
	}
}

// caseNamed reads one case, whatever call is asked about.
type caseNamed struct {
	*Store
	id string
}

func (c caseNamed) LateCharges(ctx context.Context, tenant string, _ []string) (map[string]Paid, error) {
	got, err := c.Store.LateCharges(ctx, tenant, []string{c.id})
	if p, ok := got[c.id]; ok {
		got[CaseIDFor(tenant, "p1")] = p
	}
	return got, err
}

// A charge that comes while its person resumes waits for them, and pauses the Card again after.
func TestAChargeThatComesDuringAResumePausesAgain(t *testing.T) {
	s, _ := testStore(t)
	ctx := t.Context()
	c := executing(t, s, "pc_race", "ic_race")
	if err := s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_pc_race", OutcomeNotOrdered, ""); err != nil {
		t.Fatal(err)
	}
	charge := func(id string) error {
		_, err := s.RecordMoney(ctx, MoneyEvent{EventID: id, Account: "acct_acme", Card: "ic_race", Kind: EventCapture, Amount: 100, Currency: "eur"})
		return err
	}
	if err := charge("ev_a"); err != nil {
		t.Fatal(err)
	}
	came := make(chan error, 1)
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockPauses(ctx, tx, c.Tenant); err != nil {
			return err
		}
		go func() { came <- charge("ev_b") }()
		select {
		case err := <-came:
			t.Fatalf("it didn't wait: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase.paused WHERE tenant_id = $1 AND card_id = $2`, c.Tenant, c.Card.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE purchase.card_exceptions SET resumed_at = now() WHERE tenant_id = $1 AND card_id = $2 AND resumed_at IS NULL`, c.Tenant, c.Card.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-came; err != nil {
		t.Fatal(err)
	}
	x, err := s.OpenExceptions(ctx, c.Tenant)
	if p, perr := s.PausedCard(ctx, c.Tenant, c.Card.ID); err != nil || perr != nil || len(x) != 1 || x[0].ID != "ev_b" || p.Reason == "" {
		t.Fatalf("the charge that came: %+v, paused %+v, %v %v", x, p, err, perr)
	}
}
