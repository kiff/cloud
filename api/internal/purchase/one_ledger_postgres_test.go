package purchase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tenant"
)

// oneLedger is a buying Card on Postgres beside this store, read with its
// purchase terms: its day is 10,000 in EUR, so one contract purchase (8,620
// at most) fits and a second doesn't.
func oneLedger(t *testing.T) (*Store, *mandate.Authorizer, time.Time) {
	t.Helper()
	s, now := testStore(t)
	ctx := context.Background()
	if err := tenant.ApplyCloudMeta(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	if err := mandate.ApplySchema(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ('t_acme', 't_acme', 't_acme') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `DELETE FROM cloud_meta.mandate_draws WHERE tenant_id = 't_acme'`); err != nil {
		t.Fatal(err)
	}
	cards := mandate.NewPostgresStore(s.Pool)
	card := mandate.Mandate{ID: "card_9f2c", TenantID: "t_acme", Subject: "agent://buyer", Domain: "billing", Environment: "prod",
		OnExceed: mandate.OnExceedRefuse,
		Grants: []mandate.Grant{{Action: "CHECKOUT_PAY", Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits,
			Currency: "EUR", PerPurchase: 10000, PerDay: 10000, PerDayCount: 5, PerHour: 5}}},
		ValidFrom: now.Add(-24 * time.Hour), ValidUntil: now.Add(24 * time.Hour)}
	if err := cards.Issue(ctx, card, "owner"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(cards, nil, func() time.Time { return *now })
	a.ReadsPurchaseTerms(true)
	return s, a, *now
}

// cardLimits are generous purchase-side limits: the Card's own terms
// decide in these tests.
var cardLimits = Limits{PerPurchase: 10000, PerDay: 100000}

// buy is the pay for case c drawn on the Card, its case decided in the
// Card's transaction (CardAlong).
func buy(s *Store, c Case, digest string) mandate.Request {
	return mandate.Request{Subject: "agent://buyer", Domain: "billing", Environment: "prod", Action: "CHECKOUT_PAY",
		Purchase: true, PurchaseAmount: c.Price.Max, PurchaseCurrency: c.Currency,
		Along: s.CardAlong(c, digest, cardLimits, nil)}
}

// pid is a proposal id this run alone uses.
func pid(t *testing.T, name string) string {
	return fmt.Sprintf("%s-%s-%d", t.Name(), name, time.Now().UnixNano())
}

// Invariant: with the purchase terms read, a purchase's case is decided in
// the Card's own transaction, with the Card's decision: two purchases at
// the Card's day's edge at once, one is allowed and its case approved, the
// other refused and its case refused with it, never left held for an
// approval. The case and the ledger never disagree.
// Category: money
// Attack: two buys at once at the edge of the Card's day, so both cases are approved while the Card's ledger refuses one
// Refused: the second purchase, its case ended in the same commit
func TestTwoPurchasesAtTheCardsEdgeApproveOneCaseWithItsDraw(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	ca, cb := newCase(t, "pc_edge_a"), newCase(t, "pc_edge_b")
	da, db := open(t, s, ca), open(t, s, cb)
	type result struct {
		d   mandate.Decision
		err error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i, r := range []mandate.Request{buy(s, ca, da), buy(s, cb, db)} {
		wg.Add(1)
		go func(i int, r mandate.Request) {
			defer wg.Done()
			d, err := a.Authorize(ctx, "t_acme", pid(t, fmt.Sprint(i)), r)
			results[i] = result{d, err}
		}(i, r)
	}
	wg.Wait()
	allowed := 0
	for i, c := range []Case{ca, cb} {
		r, err := s.Latest(ctx, c.Tenant, c.CaseID)
		if err != nil {
			t.Fatal(err)
		}
		ok := results[i].err == nil && results[i].d.Allowed()
		if ok {
			allowed++
		}
		if want := map[bool]string{true: StateApproved, false: StateRefused}[ok]; r.State != want {
			t.Fatalf("case %s: allowed %v (%+v %v) but the case is %s", c.CaseID, ok, results[i].d, results[i].err, r.State)
		}
	}
	if allowed != 1 {
		t.Fatalf("%d of two purchases at the Card's edge were allowed: %+v", allowed, results)
	}
}

// Invariant: a purchase its Card refused is ended with that decision, so
// the owner's approve-once can't find it held and approve it afterwards:
// nothing is approved and nothing more is drawn.
// Category: money
// Attack: the owner's approve-once on a case its buying Card already refused, past the Card's terms
// Refused: the approval (the case is no longer held)
func TestACardRefusedPurchaseCantBeApprovedOnceAfter(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	first, over := newCase(t, "pc_first"), newCase(t, "pc_over")
	df, dov := open(t, s, first), open(t, s, over)
	if d, err := a.Authorize(ctx, "t_acme", pid(t, "first"), buy(s, first, df)); err != nil || !d.Allowed() {
		t.Fatalf("the day's first purchase: %+v %v", d, err)
	}
	if d, err := a.Authorize(ctx, "t_acme", pid(t, "over"), buy(s, over, dov)); err != nil || d.Allowed() {
		t.Fatalf("past the Card's day: %+v %v", d, err)
	}
	if err := s.Decide(ctx, over.Tenant, over.CaseID, over.Version, dov, owner); !errors.Is(err, ErrNotHeld) {
		t.Fatalf("approve-once on a case the Card refused: %v", err)
	}
	if r, _ := s.Latest(ctx, over.Tenant, over.CaseID); r.State != StateRefused {
		t.Fatalf("the refused case is %s", r.State)
	}
}

// Invariant: the case is decided on the Card's own transaction, never the
// pool: when the decision is rolled back after the case was approved in it,
// the case is still held and the Card's day keeps its room.
// Category: money
// Attack: a case approved on another connection than the Card's draw, so a rolled-back draw leaves an approved case
// Refused: the approval, rolled back with the draw
func TestACaseIsDecidedOnTheCardsOwnTransaction(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	c := newCase(t, "pc_rolled_back")
	digest := open(t, s, c)
	r := buy(s, c, digest)
	approve := r.Along
	boom := errors.New("a later step failed")
	r.Along = func(ctx context.Context, tx mandate.CardTx, d mandate.Decision) error {
		if err := approve(ctx, tx, d); err != nil {
			return err
		}
		return boom
	}
	d, err := a.Authorize(ctx, "t_acme", pid(t, "rolled-back"), r)
	var along *mandate.AlongError
	if !errors.As(err, &along) || !errors.Is(err, boom) || d.Allowed() {
		t.Fatalf("a failed step: %+v %v", d, err)
	}
	if row, _ := s.Latest(ctx, c.Tenant, c.CaseID); row.State != StateHeld {
		t.Fatalf("the case after the rollback is %s, not held", row.State)
	}
	if d, err := a.Authorize(ctx, "t_acme", pid(t, "after"), buy(s, c, digest)); err != nil || !d.Allowed() {
		t.Fatalf("the same case after the rollback, on the Card's day: %+v %v", d, err)
	}
}

// Invariant: a case that can't be decided in the Card's transaction (it
// changed since it was read) undoes the Card's decision: nothing is
// allowed, and the Card's day keeps its room.
// Category: money
// Attack: a pay whose case changed since it was read draws on the Card anyway
// Refused: the pay, with its draw rolled back
func TestACaseNotApprovedUndoesItsDraw(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	c := newCase(t, "pc_stale_draw")
	open(t, s, c)
	d, err := a.Authorize(ctx, "t_acme", pid(t, "stale"), buy(s, c, "not-the-digest"))
	var along *mandate.AlongError
	if !errors.As(err, &along) || !errors.Is(err, ErrStale) || d.Allowed() {
		t.Fatalf("a stale case: %+v %v", d, err)
	}
	ok := newCase(t, "pc_after_stale")
	dok := open(t, s, ok)
	if d, err := a.Authorize(ctx, "t_acme", pid(t, "after"), buy(s, ok, dok)); err != nil || !d.Allowed() {
		t.Fatalf("the Card's day after an undone draw: %+v %v", d, err)
	}
}

// Invariant: a case is approved only with a draw on its Card: a pay its
// holder's Cards don't cover is allowed by no Card, so its case is ended,
// never approved.
// Category: money
// Attack: a pay under an action no Card of its holder covers, approved with nothing drawn
// Refused: the case, ended with the decision
func TestACaseIsNeverApprovedWithoutItsCardsDraw(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	c := newCase(t, "pc_not_covered")
	r := buy(s, c, open(t, s, c))
	r.Action = "ANOTHER_PAY"
	d, err := a.Authorize(ctx, "t_acme", pid(t, "not-covered"), r)
	if err != nil || d.Outcome != mandate.OutcomeNotCovered {
		t.Fatalf("a pay no Card covers: %+v %v", d, err)
	}
	if row, _ := s.Latest(ctx, c.Tenant, c.CaseID); row.State != StateRefused {
		t.Fatalf("the case of a pay no Card drew for is %s", row.State)
	}
}

// Invariant: a buy decided in its Card's transaction and the owner's
// approve-once on another case of the same Card, at once, both finish: the
// locks are always taken Card first, then the purchase's, so the two never
// wait on each other in a cycle.
// Category: money
// Attack: a buy and an approve-once on one Card at the same moment, deadlocked on each other's lock
// Refused: nothing; both finish in time
func TestABuyBesideAnApproveOnceOnTheSameCardBothFinish(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for round := 0; round < 5; round++ {
		bought, asked := newCase(t, fmt.Sprintf("pc_buy_%d", round)), newCase(t, fmt.Sprintf("pc_ask_%d", round))
		db, da := open(t, s, bought), open(t, s, asked)
		var wg sync.WaitGroup
		var buyErr, askErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, buyErr = a.Authorize(ctx, "t_acme", pid(t, fmt.Sprint("buy", round)), buy(s, bought, db))
		}()
		go func() {
			defer wg.Done()
			askErr = s.Decide(ctx, asked.Tenant, asked.CaseID, asked.Version, da, owner)
		}()
		wg.Wait()
		if ctx.Err() != nil {
			t.Fatalf("round %d: a buy beside an approve-once didn't finish: %v, %v", round, buyErr, askErr)
		}
		if buyErr != nil || (askErr != nil && !errors.Is(askErr, ErrOverCard) && !errors.Is(askErr, ErrRoomTaken)) {
			t.Fatalf("round %d: buy %v, approve-once %v", round, buyErr, askErr)
		}
		if _, err := s.Pool.Exec(ctx, `DELETE FROM cloud_meta.mandate_draws WHERE tenant_id = 't_acme'`); err != nil {
			t.Fatal(err)
		}
	}
}

// Invariant: a case that can't be ended with its Card's refusal undoes that
// decision too: the error comes out of the Card's transaction, never
// swallowed, so a refusal never commits while its case stays held for an
// approval.
// Category: money
// Attack: the Card refuses a purchase but its case's end fails, so the case stays held for an approve-once
// Refused: the Card's decision, rolled back with the failed end
func TestACaseNotEndedWithItsRefusalUndoesTheRefusal(t *testing.T) {
	s, a, _ := oneLedger(t)
	ctx := context.Background()
	first, over := newCase(t, "pc_first_end"), newCase(t, "pc_over_end")
	df := open(t, s, first)
	open(t, s, over)
	if d, err := a.Authorize(ctx, "t_acme", pid(t, "first"), buy(s, first, df)); err != nil || !d.Allowed() {
		t.Fatalf("the day's first purchase: %+v %v", d, err)
	}
	d, err := a.Authorize(ctx, "t_acme", pid(t, "over"), buy(s, over, "not-the-digest"))
	var along *mandate.AlongError
	if !errors.As(err, &along) || !errors.Is(err, ErrStale) || d.Allowed() {
		t.Fatalf("a refusal whose case can't be ended: %+v %v", d, err)
	}
}
