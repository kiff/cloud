package purchase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/testdb"

	"github.com/jackc/pgx/v5"
)

func testStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := permit.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM cloud_meta.permit_bindings WHERE tenant_id = 't_acme'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE purchase.cases, purchase.room, purchase.authorizations, purchase.accounts, purchase.events, purchase.card_events, purchase.paused, purchase.card_exceptions, purchase.checkout_nonces, purchase.known_merchants, purchase.merchant_asks, purchase.merchant_changes, purchase.issuer_declines`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 28, 9, 15, 0, 0, time.UTC)
	s := &Store{Pool: pool, Now: func() time.Time { return now }, Ceiling: Ceiling{Currency: "EUR", Account: 1 << 40, All: 1 << 40}}
	// The contract's Card stands as the case names it, and its shop is one its owner has bought from.
	c, _ := contractCase(t)
	s.Stands = &CardStands{Pays: func(string) bool { return true }, Paused: s.PausedCard,
		Card: func(context.Context, string, string) (mandate.Mandate, int, bool, error) {
			return mandate.Mandate{ID: c.Card.ID, Subject: c.Agent, Grants: []mandate.Grant{{Action: "pay", Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: c.Currency}}}}, c.Card.Version, true, nil
		}}
	boughtFrom(t, s, "pc_known_shop", c.Tenant, c.Merchant.Site)
	if err := s.SetAccount(ctx, "t_acme", "acct_acme"); err != nil {
		t.Fatal(err)
	}
	return s, &now
}

// boughtFrom keeps a purchase tenant's owner approved themselves at site, months ago, and the bank's word that it was charged.
func boughtFrom(t *testing.T, s *Store, caseID, tenant, site string) {
	t.Helper()
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	if _, err := s.Pool.Exec(context.Background(), `INSERT INTO purchase.cases (tenant_id, case_id, version, digest, body, state, card_id, currency, max_amount, decided, decided_at, approved_once, outcome, created_at, updated_at)
		VALUES ($1, $2, 1, 'sha256:first', jsonb_build_object('merchant', jsonb_build_object('site', $3::text)), 'done', 'card_first', 'EUR', 100, '{"decided_by":"owner"}', $4, true, 'ordered', $4, $4)`,
		tenant, caseID, site, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(context.Background(), `INSERT INTO purchase.card_events (event_id, tenant_id, case_id, version, card, kind, authorization_id, amount, at) VALUES ('evt_' || $2, $1, $2, 1, 'ic_first', 'capture', 'iauth_first', 100, $3)`,
		tenant, caseID, at); err != nil {
		t.Fatal(err)
	}
}

// newCase is the contract's case under another id (and, for a second
// purchase on the same Card, another checkout).
func newCase(t *testing.T, id string) Case {
	c, _ := contractCase(t)
	c.CaseID = id
	c.Reference.Checkout = "chk_" + id
	// Each is for things of its own: the same things twice wait for word of the first (UnsettledBefore).
	c.Lines = append([]Line(nil), c.Lines...)
	c.Lines[0].Name += " " + id
	return c
}

// payMinted has KIFF have minted the pay's permit of the case that holder executes.
func payMinted(t *testing.T, s *Store, tenant, holder string, minted bool) {
	t.Helper()
	if _, err := s.Pool.Exec(context.Background(), `INSERT INTO cloud_meta.permit_bindings (tenant_id, op, tool, args_sha256, audience, permit_jti, minted_at, created_at)
		VALUES ($1, $2::text, 'browse_pay', 'x', 'https://planque.test/mcp/t/g', CASE WHEN $3::boolean THEN $2::text END, CASE WHEN $3::boolean THEN now() END, now())`, tenant, PayOp(holder), minted); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, s *Store, c Case) string {
	t.Helper()
	d, err := s.Open(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var owner = Decision{By: ByOwner, Signature: "sig_1", ApproverRole: "owner", Card: CardRef{ID: "card_9f2c", Version: 4}, Limits: Limits{PerDay: 20000}}

// A stale answer is refused: another version or another digest.
func TestADecisionNamesTheCurrentVersionAndDigest(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := newCase(t, "pc_stale")
	d1 := open(t, s, c)
	c2 := c
	c2.Version = 2
	c2.Delivery.Line1 = "1 other street"
	d2 := open(t, s, c2)
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, d1, owner); !errors.Is(err, ErrStale) {
		t.Fatalf("the old version: %v", err)
	}
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 2, d1, owner); !errors.Is(err, ErrStale) {
		t.Fatalf("the old digest: %v", err)
	}
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 2, d2, owner); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); r.State != StateSuperseded {
		t.Fatalf("version 1: %s", r.State)
	}
}

// Two decisions racing for a Card's last room: one wins, the other's case
// stays held, and no room is spent twice.
func TestTwoPurchasesForTheLastRoomReserveItOnce(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	limits := owner
	limits.Limits.PerDay = 10000 // room for one €86.20 case, not two
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		c := newCase(t, fmt.Sprintf("pc_race_%d", i))
		d := open(t, s, c)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = s.Decide(ctx, c.Tenant, c.CaseID, 1, d, limits)
		}(i)
	}
	wg.Wait()
	won, taken := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, ErrRoomTaken), errors.Is(err, ErrOverCard):
			// The second to lock the room counts the first's reservation
			// (ErrOverCard); one past the lock at the same instant meets the
			// room's conditional update (ErrRoomTaken). Either way, one buys.
			taken++
		default:
			t.Fatal(err)
		}
	}
	if won != 1 || taken != 1 {
		t.Fatalf("won %d, room taken %d", won, taken)
	}
}

// Within limits: the per-purchase limit, the category, and a count limit, so
// a loop of small buys can't drain the day.
func TestWithinLimitsChecksEachLimitAndTheCount(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	within := Decision{By: ByCardLimits, Card: CardRef{ID: "card_9f2c", Version: 4},
		Limits: Limits{PerPurchase: 10000, PerDay: 100000, PerHourCount: 2, Categories: []string{"5943"}}}
	for i := 0; i < 3; i++ {
		c := newCase(t, fmt.Sprintf("pc_count_%d", i))
		d := open(t, s, c)
		err := s.Decide(ctx, c.Tenant, c.CaseID, 1, d, within)
		if i < 2 && err != nil {
			t.Fatalf("purchase %d: %v", i, err)
		}
		if i == 2 && !errors.Is(err, ErrOverCard) {
			t.Fatalf("the third in an hour: %v", err)
		}
	}
	over := within
	over.Limits.PerPurchase = 5000
	c := newCase(t, "pc_over")
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), over); !errors.Is(err, ErrOverCard) {
		t.Fatalf("over the per-purchase limit: %v", err)
	}
	other := within
	other.Limits.Categories = []string{"5651"}
	c = newCase(t, "pc_category")
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), other); !errors.Is(err, ErrOutsideLimits) {
		t.Fatalf("another category: %v", err)
	}
}

// A case read from a page names no category: the Card's limits decide it
// on its amounts and counts, and the category is the card's, checked at the
// authorization. A shop in another category is declined there, and the case
// ends not bought with its room released; its receipt shows the issuer's
// category beside the case's none.
func TestACaseWithNoCategoryLeavesItToTheCard(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	within := Decision{By: ByCardLimits, Card: CardRef{ID: "card_9f2c", Version: 4},
		Limits: Limits{PerPurchase: 10000, PerDay: 100000, PerHourCount: 5, Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}}}
	over := within
	over.Limits.PerPurchase = 5000
	c := newCase(t, "pc_nocat_over")
	c.Merchant.Category = ""
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), over); !errors.Is(err, ErrOverCard) {
		t.Fatalf("no category is no way past the amount: %v", err)
	}
	c = newCase(t, "pc_nocat")
	c.Merchant.Category = ""
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), within); err != nil {
		t.Fatalf("within limits with no category: %v", err)
	}
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_nocat"); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, "ic_nocat"); err != nil {
		t.Fatal(err)
	}
	a := auth("iauth_nocat", "ic_nocat", 8420)
	a.Category = "clothing_stores"
	if got := s.Authorize(ctx, a); got.Approved || got.Reason != DeclineCategory {
		t.Fatalf("another category at the card: %+v", got)
	}
	if err := s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_nocat", OutcomeNotOrdered, EndedDeclinedAtAuth); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Get(ctx, c.Tenant, c.CaseID, 1)
	var used int64
	s.Pool.QueryRow(ctx, `SELECT used FROM purchase.room WHERE card_id = $1`, c.Card.ID).Scan(&used)
	if r.State != StateNotBought || r.Ended != EndedDeclinedAtAuth || used != 0 {
		t.Fatalf("state %s ended %s room used %d", r.State, r.Ended, used)
	}
	rc, err := s.ReceiptOf(ctx, c.Tenant, c.CaseID, "u_ana")
	if err != nil {
		t.Fatal(err)
	}
	if rc.States.Case != StateNotBought || rc.Merchant.Case.Category != "" || rc.Merchant.Issuer.Category != "clothing_stores" {
		t.Fatalf("receipt %+v", rc)
	}
}

func decided(t *testing.T, s *Store, id string) Case {
	t.Helper()
	c := newCase(t, id)
	if err := s.Decide(context.Background(), c.Tenant, c.CaseID, 1, open(t, s, c), owner); err != nil {
		t.Fatal(err)
	}
	return c
}

// The same case executed twice at once gives one execution; the second
// caller gets the first's state.
func TestTheSameCaseExecutedTwiceAtOnceGivesOneExecution(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := decided(t, s, "pc_lease")
	var wg sync.WaitGroup
	taken := make([]bool, 2)
	for i := range taken {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, fmt.Sprintf("exe_%d", i))
			if err != nil {
				t.Error(err)
			}
			taken[i] = ok
		}(i)
	}
	wg.Wait()
	if taken[0] == taken[1] {
		t.Fatalf("leases taken: %v", taken)
	}
}

// An unknown outcome blocks every retry until it's reconciled, and either
// word ends the case for good, with time left: as not ordered, its room is
// back and what's bought next is a purchase of its own.
func TestAnUnknownOutcomeBlocksARetryUntilReconciled(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for _, ordered := range []bool{false, true} {
		c := decided(t, s, fmt.Sprintf("pc_unknown_%v", ordered))
		if _, ok, _ := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_1"); !ok {
			t.Fatal("first lease")
		}
		if err := s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_1", OutcomeUnknown, ""); err != nil {
			t.Fatal(err)
		}
		if r, ok, _ := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_2"); ok || r.State != StateUnknown {
			t.Fatalf("a retry while unknown: %v %s", ok, r.State)
		}
		if err := s.Reconcile(ctx, c.Tenant, c.CaseID, 1, ordered); err != nil {
			t.Fatal(err)
		}
		r, ok, _ := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_2")
		want := map[bool]string{true: StateDone, false: StateNotBought}[ordered]
		if ok || r.State != want || r.Ended != "" || !ordered && r.Reserved != 0 {
			t.Fatalf("reconciled, ordered %v, then a retry: taken %v, %s, reserved %d, ended %q; want %s", ordered, ok, r.State, r.Reserved, r.Ended, want)
		}
	}
}

// An unknown outcome with an authorization standing never returns to
// approved: it ends, not bought.
func TestAnUnknownCaseWithAStandingAuthorizationEnds(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := decided(t, s, "pc_standing")
	s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_1")
	if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, "ic_standing"); err != nil {
		t.Fatal(err)
	}
	if a := s.Authorize(ctx, auth("iauth_s", "ic_standing", 8420)); !a.Approved {
		t.Fatalf("authorization: %+v", a)
	}
	s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_1", OutcomeUnknown, "")
	if err := s.Reconcile(ctx, c.Tenant, c.CaseID, 1, false); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Get(ctx, c.Tenant, c.CaseID, 1); r.State != StateNotBought {
		t.Fatalf("state %s", r.State)
	}
}

func auth(id, card string, amount int64) Auth {
	return Auth{ID: id, Card: card, Account: "acct_acme", Amount: amount, Currency: "EUR", MerchantName: "PAPETERIE LUMIERE LYON", MerchantCountry: "FR",
		Category: "stationery_office_supplies_printing_and_writing_paper", CategoryCode: "5943", Verification: "exempted"}
}

func executing(t *testing.T, s *Store, id, card string) Case {
	t.Helper()
	ctx := context.Background()
	c := decided(t, s, id)
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+id); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, card); err != nil {
		t.Fatal(err)
	}
	return c
}

// The live authorization approves only the matching case, once: a second
// authorization, another amount, currency, shop or category, an hour later,
// or an unknown card is declined; a repeat of the same id answers the same.
func TestTheLiveAuthorizationApprovesOnlyTheMatchingCaseOnce(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	executing(t, s, "pc_auth", "ic_auth")
	if a := s.Authorize(ctx, auth("iauth_1", "ic_auth", 8570)); !a.Approved {
		t.Fatalf("the matching authorization: %+v", a)
	}
	if a := s.Authorize(ctx, auth("iauth_1", "ic_auth", 8570)); !a.Approved {
		t.Fatalf("its repeat: %+v", a)
	}
	if a := s.Authorize(ctx, auth("iauth_2", "ic_auth", 100)); a.Approved || a.Reason != DeclineTwice {
		t.Fatalf("a second: %+v", a)
	}
	inc := auth("iauth_3", "ic_auth", 100)
	inc.Incremental = true
	if a := s.Authorize(ctx, inc); a.Approved || a.Reason != DeclineAmount {
		t.Fatalf("an incremental past the maximum: %+v", a)
	}
	executing(t, s, "pc_auth_b", "ic_b")
	for name, a := range map[string]Auth{
		"over the maximum":  auth("x1", "ic_b", 8621),
		"another currency":  func() Auth { a := auth("x2", "ic_b", 100); a.Currency = "GBP"; return a }(),
		"another shop":      func() Auth { a := auth("x3", "ic_b", 100); a.MerchantName = "LOOKALIKE PAPETERIE"; return a }(),
		"another country":   func() Auth { a := auth("x4", "ic_b", 100); a.MerchantCountry = "BE"; return a }(),
		"another category":  func() Auth { a := auth("x5", "ic_b", 100); a.Category = "clothing_stores"; return a }(),
		"a required check":  func() Auth { a := auth("x6", "ic_b", 100); a.Verification = "required"; return a }(),
		"an unknown card":   auth("x7", "ic_nobody", 100),
		"incremental first": func() Auth { a := auth("x8", "ic_b", 100); a.Incremental = true; return a }(),
		"another account":   func() Auth { a := auth("x10", "ic_b", 100); a.Account = "acct_other"; return a }(),
	} {
		if got := s.Authorize(ctx, a); got.Approved {
			t.Errorf("%s: approved", name)
		}
	}
	*now = now.Add(16 * time.Minute)
	if a := s.Authorize(ctx, auth("x9", "ic_b", 100)); a.Approved || a.Reason != DeclineExpired {
		t.Fatalf("after 15 minutes: %+v", a)
	}
}

// Two authorizations on one card at once: one is approved.
func TestTwoAuthorizationsAtOnceAreApprovedOnce(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	executing(t, s, "pc_twice", "ic_twice")
	var wg sync.WaitGroup
	answers := make([]Answer, 2)
	for i := range answers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			answers[i] = s.Authorize(ctx, auth(fmt.Sprintf("iauth_t%d", i), "ic_twice", 8420))
		}(i)
	}
	wg.Wait()
	if answers[0].Approved == answers[1].Approved {
		t.Fatalf("answers: %+v", answers)
	}
}

// An approved case unused in its time ends, its room released.
func TestAnUnusedCaseExpiresAndReleasesItsRoom(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	c := decided(t, s, "pc_expire")
	*now = now.Add(15*time.Minute + time.Second)
	if n, err := s.Expire(ctx); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
	r, _ := s.Get(ctx, c.Tenant, c.CaseID, 1)
	var used int64
	s.Pool.QueryRow(ctx, `SELECT used FROM purchase.room WHERE card_id = $1`, c.Card.ID).Scan(&used)
	if r.State != StateExpired || r.Ended != EndedNotUsedInTime || used != 0 {
		t.Fatalf("state %s ended %s room used %d", r.State, r.Ended, used)
	}
}

// Two within-limits decisions at once on a Card's last count: one passes,
// the other is held for the owner, never both.
func TestTwoWithinLimitsDecisionsAtOnceCountEachOther(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	within := Decision{By: ByCardLimits, Card: CardRef{ID: "card_9f2c", Version: 4},
		Limits: Limits{PerPurchase: 10000, PerDay: 1000000, PerHourCount: 1, Categories: []string{"5943"}}}
	for round := 0; round < 5; round++ {
		if _, err := s.Pool.Exec(ctx, `TRUNCATE purchase.cases, purchase.room`); err != nil {
			t.Fatal(err)
		}
		k := newCase(t, "x")
		if _, err := s.Pool.Exec(ctx, `DELETE FROM purchase.card_events`); err != nil {
			t.Fatal(err)
		}
		boughtFrom(t, s, "pc_known_shop", k.Tenant, k.Merchant.Site)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			c := newCase(t, fmt.Sprintf("pc_counted_%d_%d", round, i))
			d := open(t, s, c)
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errs[i] = s.Decide(ctx, c.Tenant, c.CaseID, 1, d, within)
			}(i)
		}
		wg.Wait()
		passed := 0
		for _, err := range errs {
			if err == nil {
				passed++
			} else if !errors.Is(err, ErrOverCard) {
				t.Fatal(err)
			}
		}
		if passed != 1 {
			t.Fatalf("round %d: %d passed a count of 1: %v", round, passed, errs)
		}
	}
}

// Two decisions at once on one Card, in two currencies: each has its own room
// row, but the Card's counts span both, so the second still counts the first.
func TestTwoDecisionsInTwoCurrenciesAtOnceCountEachOther(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	once := owner
	once.Limits = Limits{PerDay: 1000000, PerHourCount: 1}
	for round := 0; round < 20; round++ {
		if _, err := s.Pool.Exec(ctx, `TRUNCATE purchase.cases, purchase.room`); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, currency := range []string{"EUR", "USD"} {
			c := newCase(t, fmt.Sprintf("pc_currency_%d_%d", round, i))
			c.Currency = currency
			d := open(t, s, c)
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errs[i] = s.Decide(ctx, c.Tenant, c.CaseID, 1, d, once)
			}(i)
		}
		wg.Wait()
		passed := 0
		for _, err := range errs {
			if err == nil {
				passed++
			} else if !errors.Is(err, ErrOverCard) {
				t.Fatal(err)
			}
		}
		if passed != 1 {
			t.Fatalf("round %d: %d passed a count of 1: %v", round, passed, errs)
		}
	}
}

// An execution whose holder never finished becomes unknown past its lease.
func TestADeadLeaseHolderLeavesTheCaseUnknown(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	c := decided(t, s, "pc_dead")
	if _, ok, _ := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_dead"); !ok {
		t.Fatal("lease")
	}
	payMinted(t, s, c.Tenant, "exe_dead", true)
	if n, _ := s.SweepLeases(ctx); n != 0 {
		t.Fatalf("swept a live lease: %d", n)
	}
	*now = now.Add(16 * time.Minute)
	if n, err := s.SweepLeases(ctx); err != nil || n != 1 {
		t.Fatalf("swept %d %v", n, err)
	}
	if r, ok, _ := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_2"); ok || r.State != StateUnknown {
		t.Fatalf("after the sweep: %v %s", ok, r.State)
	}
}

// Invariant: a purchase whose pay KIFF never let go is over, and nobody is asked whether it happened
// Category: truth of what's said
// Attack: no card could be made, or KIFF stopped before the pay's permit: nothing was sent, and past its lease its owner is asked
// "Did this happen?", with the same things held back until they answer; or a pay that may have gone is called not bought
// Refused: with no permit ever minted for its pay it ends as not bought, its room back, and the same things can be bought; one
// minted, one submitted, or one with money on its card is never ended so
func TestAPurchaseWhosePayNeverWentOutIsOver(t *testing.T) {
	// Either pass may come first, and each knows by itself which are its own.
	t.Run("the sweep first", func(t *testing.T) { payNeverWentOut(t, true) })
	t.Run("the ending first", func(t *testing.T) { payNeverWentOut(t, false) })
}

func payNeverWentOut(t *testing.T, sweepFirst bool) {
	t.Helper()
	s, now := testStore(t)
	ctx := context.Background()
	leased := func(id string) Case {
		t.Helper()
		c := newCase(t, id)
		yes := owner
		yes.Limits = Limits{PerDay: 100000} // room for all four in one day
		if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), yes); err != nil {
			t.Fatal(id, err)
		}
		if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+id); !ok || err != nil {
			t.Fatal(id, err)
		}
		return c
	}
	never, bound, gone, money := leased("pc_never"), leased("pc_bound"), leased("pc_gone"), leased("pc_money")
	payMinted(t, s, bound.Tenant, "exe_pc_bound", false) // asked for, and never given
	payMinted(t, s, gone.Tenant, "exe_pc_gone", true)
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET authorized = 100 WHERE case_id = 'pc_money'`); err != nil {
		t.Fatal(err)
	}
	run := func(what string, f func(context.Context) (int, error), want int) {
		t.Helper()
		if n, err := f(ctx); err != nil || n != want {
			t.Fatalf("%s: %d, %v; want %d", what, n, err, want)
		}
	}
	run("the sweep within their lease", s.SweepLeases, 0)
	run("ended within their lease", s.EndUnsent, 0)
	// Just past its lease a permit asked for in time may still be on its way.
	*now = now.Add(ValidFor*time.Second + time.Minute)
	run("ended a minute past their lease", s.EndUnsent, 0)
	*now = now.Add(2 * time.Minute)
	if sweepFirst {
		run("the sweep, of the two that may have been paid", s.SweepLeases, 2)
	}
	run("ended, whose pay never went", s.EndUnsent, 2)
	if !sweepFirst {
		run("the sweep, of the two that may have been paid", s.SweepLeases, 2)
	}
	run("ended again", s.EndUnsent, 0)
	for _, c := range []struct {
		c     Case
		state string
	}{{never, StateNotBought}, {bound, StateNotBought}, {gone, StateUnknown}, {money, StateUnknown}} {
		r, err := s.Get(ctx, c.c.Tenant, c.c.CaseID, 1)
		if err != nil || r.State != c.state || (c.state == StateNotBought) != (r.Reserved == 0) {
			t.Errorf("%s: %s, %d reserved, %v; want %s", c.c.CaseID, r.State, r.Reserved, err, c.state)
		}
		again := c.c
		again.CaseID = c.c.CaseID + "_again"
		if u, err := s.UnsettledBefore(ctx, again); err != nil || (u != nil) != (c.state == StateUnknown) {
			t.Errorf("the same things after %s: %+v %v", c.c.CaseID, u, err)
		}
	}
}

// Invariant: a pay the connection server refused with nothing sent is over at its lease's end, and nobody is asked about it
// Category: money
// Attack: the word is kept for another execution, other terms or a pay that was handed over; its card is charged after it; or the
// case ends on that word with something of the bank's on it, or before its lease is over
// Refused: each: the word is this execution's alone, no charge is approved after it, and with an authorization or a capture on
// the case, one the bank declined too, it stays unknown and its person is asked
func TestAPayRefusedWithNothingSentIsOver(t *testing.T) {
	t.Run("the sweep first", func(t *testing.T) { payRefused(t, true) })
	t.Run("the ending first", func(t *testing.T) { payRefused(t, false) })
}

func payRefused(t *testing.T, sweepFirst bool) {
	t.Helper()
	s, now := testStore(t)
	ctx := context.Background()
	if _, err := s.Pool.Exec(ctx, `INSERT INTO purchase.accounts (tenant_id, account) VALUES ('t_acme', 'acct_acme') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	digests := map[string]string{}
	leased := func(id string) Case {
		t.Helper()
		c := newCase(t, id)
		yes := owner
		yes.Limits = Limits{PerDay: 100000}
		digests[id] = open(t, s, c)
		if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, digests[id], yes); err != nil {
			t.Fatal(id, err)
		}
		if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+id); !ok || err != nil {
			t.Fatal(id, err)
		}
		if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, "ic_"+id); err != nil {
			t.Fatal(id, err)
		}
		payMinted(t, s, c.Tenant, "exe_"+id, true)
		return c
	}
	refuse := func(c Case, holder, digest, code string) error {
		return s.PayRefused(ctx, c.Tenant, c.CaseID, 1, holder, digest, code)
	}
	over, off, charged, captured, silent, sent := leased("pc_over"), leased("pc_off"), leased("pc_charged"), leased("pc_captured"), leased("pc_silent"), leased("pc_sent")
	if err := s.Submitted(ctx, sent.Tenant, sent.CaseID, 1, "exe_pc_sent", "grt_1", "as_1"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"another holder's": refuse(silent, "exe_other", digests["pc_silent"], "checkout_changed"),
		"other terms":      refuse(silent, "exe_pc_silent", "sha256:other", "checkout_changed"),
		"no code":          refuse(silent, "exe_pc_silent", digests["pc_silent"], ""),
		"one handed over":  refuse(sent, "exe_pc_sent", digests["pc_sent"], "checkout_changed"),
	} {
		if !errors.Is(err, ErrNotExecuting) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for c, code := range map[*Case]string{&over: "checkout_changed", &off: "pay_off", &charged: "checkout_changed", &captured: "checkout_changed"} {
		for range 2 { // said again, it's the same
			if err := refuse(*c, "exe_"+c.CaseID, digests[c.CaseID], code); err != nil {
				t.Fatal(c.CaseID, err)
			}
		}
	}
	if a := s.Authorize(ctx, auth("iauth_after", "ic_pc_charged", charged.Price.Total)); a.Approved {
		t.Fatalf("a charge after the refusal: %+v", a)
	}
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "ev_late", Account: "acct_acme", Card: "ic_pc_captured", Kind: EventCapture, Amount: 100, Currency: "eur"}); err != nil {
		t.Fatal(err)
	}
	run := func(what string, f func(context.Context) (int, error), want int) {
		t.Helper()
		if n, err := f(ctx); err != nil || n != want {
			t.Fatalf("%s: %d, %v; want %d", what, n, err, want)
		}
	}
	run("ended within their lease", s.EndUnsent, 0)
	*now = now.Add(ValidFor*time.Second + 3*time.Minute)
	if sweepFirst {
		run("the sweep, of the three that may have been paid", s.SweepLeases, 3)
	}
	run("ended, refused with nothing sent", s.EndUnsent, 2)
	if !sweepFirst {
		run("the sweep, of the three that may have been paid", s.SweepLeases, 3)
	}
	for _, c := range []struct {
		c            Case
		state, ended string
	}{{over, StateNotBought, "checkout_changed"}, {off, StateNotBought, ""}, {charged, StateUnknown, ""}, {captured, StateUnknown, ""}, {silent, StateUnknown, ""}, {sent, StateExecuting, ""}} {
		r, err := s.Get(ctx, c.c.Tenant, c.c.CaseID, 1)
		if err != nil || r.State != c.state || r.Ended != c.ended || (c.state == StateNotBought) != (r.Reserved == 0) || (c.state == StateNotBought) != (r.Outcome == OutcomeNotOrdered) {
			t.Errorf("%s: %s %q %s, %d reserved, %v; want %s %q", c.c.CaseID, r.State, r.Ended, r.Outcome, r.Reserved, err, c.state, c.ended)
		}
	}
	// What the bank says later wins: a capture on the one that's over pauses its Card, and its person is told.
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "ev_later", Account: "acct_acme", Card: "ic_pc_over", Kind: EventCapture, Amount: 100, Currency: "eur"}); err != nil {
		t.Fatal(err)
	}
	if p, err := s.PausedCard(ctx, over.Tenant, over.Card.ID); err != nil || p.Reason == "" {
		t.Errorf("a capture after the end: %+v %v", p, err)
	}
}

// The ending and the pay's permit meet at the case's own lock. Asked while the ending is under way, StillExecuting waits for it;
// and a case whose permit was marked after the ending's look at the list isn't ended.
func TestAnEndingAndAPaysPermitNeverBothGoThrough(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := decided(t, s, "pc_meet")
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_meet"); !ok || err != nil {
		t.Fatal(err)
	}
	if still, err := s.StillExecuting(ctx, c.Tenant, c.CaseID, 1, "exe_meet"); !still || err != nil {
		t.Fatalf("executing: %v %v", still, err)
	}
	if still, _ := s.StillExecuting(ctx, c.Tenant, c.CaseID, 1, "exe_other"); still {
		t.Fatal("another call's")
	}
	payMinted(t, s, c.Tenant, "exe_meet", true)
	end := func(unless string, before func()) int {
		n := 0
		if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			var err error
			// The list as it stood before the mark.
			n, err = endAll(ctx, tx, StateNotBought, s.now(), `SELECT tenant_id, case_id, version FROM purchase.cases WHERE case_id = 'pc_meet' AND $1::timestamptz IS NOT NULL FOR UPDATE`, s.now(), unless)
			before()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := end(payPermit, func() {}); n != 0 {
		t.Fatal("ended with its pay's permit marked")
	}
	answer := make(chan bool, 1)
	if n := end("", func() {
		go func() {
			still, err := s.StillExecuting(ctx, c.Tenant, c.CaseID, 1, "exe_meet")
			answer <- still || err != nil
		}()
		select {
		case <-answer:
			t.Error("answered while the ending was under way")
		case <-time.After(300 * time.Millisecond):
		}
	}); n != 1 {
		t.Fatal("not ended")
	}
	if <-answer {
		t.Fatal("still executing, after its end")
	}
}

// Not ordered with an authorization standing is unknown, and its room
// stays reserved.
func TestNotOrderedWithMoneyAuthorizedIsUnknown(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_money_stands", "ic_money")
	if a := s.Authorize(ctx, auth("iauth_m", "ic_money", 8420)); !a.Approved {
		t.Fatalf("authorization %+v", a)
	}
	if err := s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_pc_money_stands", OutcomeNotOrdered, EndedAddressChanged); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Get(ctx, c.Tenant, c.CaseID, 1)
	if r.State != StateUnknown || r.Reserved != c.Price.Max {
		t.Fatalf("state %s reserved %d", r.State, r.Reserved)
	}
}

// A hold is linked once to a held case, and its answer's line is that
// case version's.
func TestAHoldNamesItsCase(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := newCase(t, "pc_hold")
	digest := open(t, s, c)
	if err := s.Hold(ctx, c.Tenant, c.CaseID, 1, "exc_1", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Hold(ctx, c.Tenant, c.CaseID, 1, "exc_1", false); err != nil {
		t.Fatalf("the same hold said again: %v", err)
	}
	if err := s.Hold(ctx, c.Tenant, c.CaseID, 1, "exc_2", false); !errors.Is(err, ErrNotHeld) {
		t.Fatalf("a second hold: %v", err)
	}
	r, err := s.ByException(ctx, c.Tenant, "exc_1")
	if err != nil || r.Case.CaseID != c.CaseID || r.Digest != digest {
		t.Fatalf("by hold: %+v %v", r, err)
	}
	if _, err := s.ByException(ctx, "t_other", "exc_1"); !errors.Is(err, ErrNoCase) {
		t.Fatalf("another tenant's hold: %v", err)
	}
	if AnswerLine(r.Case.CaseID, r.Case.Version, r.Digest) != "purchase:pc_hold:1:"+digest {
		t.Fatal("line")
	}
}

// The Card is the ceiling for every decision, the owner's included: an
// owner's approval over any of the Card's own limits is refused, naming it,
// and nothing is approved (the owner widens the Card to allow it). Each
// limit, for each decider: the per-purchase limit, the purchases an hour and
// a day, and the day's amount. The counts and the day's room count every
// purchase decided on the Card, whoever decided it.
func TestTheCardIsTheCeilingForEveryDecision(t *testing.T) {
	ctx := context.Background()
	card := CardRef{ID: "card_9f2c", Version: 4}
	// The contract's case is €86.20 (8620 at most).
	for _, by := range []Decision{{By: ByOwner, Signature: "exc_1", Approver: "owner_1", Method: "device_biometric", Card: card}, {By: ByCardLimits, Card: card}} {
		for _, c := range []struct {
			name   string
			limits Limits
			before int // purchases decided on the Card first, each within every limit
			says   string
		}{
			{"the per-purchase limit", Limits{PerPurchase: 5000}, 0, "over the Card's per-purchase limit"},
			{"the purchases an hour", Limits{PerHourCount: 1}, 1, "over the Card's purchases an hour"},
			{"the purchases a day", Limits{PerDayCount: 2}, 2, "over the Card's purchases a day"},
			{"the day's amount", Limits{PerDay: 10000}, 1, "over the Card's limit for the day"},
		} {
			t.Run(by.By+": "+c.name, func(t *testing.T) {
				s, _ := testStore(t)
				d := by
				d.Limits = c.limits
				d.Limits.Categories = []string{"5943"}
				for i := 0; i < c.before; i++ {
					// The earlier purchases are decided by the other decider, so the
					// counts are seen to count both.
					first := Decision{By: ByOwner, Signature: "exc_0", Card: card, Limits: Limits{}}
					if by.By == ByOwner {
						first = Decision{By: ByCardLimits, Card: card, Limits: Limits{Categories: []string{"5943"}}}
					}
					pc := newCase(t, fmt.Sprintf("pc_before_%d", i))
					if err := s.Decide(ctx, pc.Tenant, pc.CaseID, 1, open(t, s, pc), first); err != nil {
						t.Fatalf("purchase %d before: %v", i, err)
					}
				}
				pc := newCase(t, "pc_over_card")
				err := s.Decide(ctx, pc.Tenant, pc.CaseID, 1, open(t, s, pc), d)
				if !errors.Is(err, ErrOverCard) || !strings.Contains(err.Error(), c.says) {
					t.Fatalf("decided over %s: %v", c.name, err)
				}
				var state string
				if err := s.Pool.QueryRow(ctx, `SELECT state FROM purchase.cases WHERE case_id = 'pc_over_card'`).Scan(&state); err != nil || state != StateHeld {
					t.Fatalf("the case after a refused decision: %q %v", state, err)
				}
				// Over the Card is no reason to hold it within limits: OverCard
				// says so before any decision.
				if err := s.OverCard(ctx, pc, d.Limits); !errors.Is(err, ErrOverCard) {
					t.Fatalf("OverCard: %v", err)
				}
			})
		}
	}
}

// The owner's approval within the Card's limits reserves its room and counts:
// a within-limits purchase afterwards sees that room used.
func TestTheOwnersApprovalCountsTowardTheCardsLimits(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	limits := Limits{PerPurchase: 10000, PerDay: 10000, PerHourCount: 5, Categories: []string{"5943"}}
	first := newCase(t, "pc_owner_first")
	byOwner := Decision{By: ByOwner, Signature: "exc_1", Card: CardRef{ID: "card_9f2c", Version: 4}, Limits: limits}
	if err := s.Decide(ctx, first.Tenant, first.CaseID, 1, open(t, s, first), byOwner); err != nil {
		t.Fatalf("the owner's approval within the Card: %v", err)
	}
	within := Decision{By: ByCardLimits, Card: CardRef{ID: "card_9f2c", Version: 4}, Limits: limits}
	after := newCase(t, "pc_within_after")
	if err := s.Decide(ctx, after.Tenant, after.CaseID, 1, open(t, s, after), within); !errors.Is(err, ErrOverCard) {
		t.Fatalf("within limits after the owner used the day: %v", err)
	}
}

// A Card's day is its calendar day in its own time zone, as every other day
// on a Card is: in Auckland, 23:45 and 00:15 are two days' room, though both
// are the same day in UTC.
func TestADaysRoomIsTheCardsCalendarDay(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	limits := owner
	limits.Limits = Limits{PerDay: 10000}.In("Pacific/Auckland") // room for one €86.20 case a day
	*now = time.Date(2026, 11, 28, 10, 45, 0, 0, time.UTC)       // 23:45 on 28 Nov in Auckland
	first := newCase(t, "pc_day_1")
	if err := s.Decide(ctx, first.Tenant, first.CaseID, 1, open(t, s, first), limits); err != nil {
		t.Fatal(err)
	}
	*now = time.Date(2026, 11, 28, 11, 15, 0, 0, time.UTC) // 00:15 on 29 Nov in Auckland
	second := newCase(t, "pc_day_2")
	if err := s.Decide(ctx, second.Tenant, second.CaseID, 1, open(t, s, second), limits); err != nil {
		t.Fatalf("the next day in Auckland: %v", err)
	}
	var day string
	if err := s.Pool.QueryRow(ctx, `SELECT room_day::text FROM purchase.cases WHERE case_id = 'pc_day_2'`).Scan(&day); err != nil || day != "2026-11-29" {
		t.Fatalf("room_day = %q %v", day, err)
	}
	// The same instants in UTC are one day: the second has no room.
	utc := owner
	utc.Limits = Limits{PerDay: 10000}
	if _, err := s.Pool.Exec(ctx, `TRUNCATE purchase.cases, purchase.room`); err != nil {
		t.Fatal(err)
	}
	*now = time.Date(2026, 11, 28, 10, 45, 0, 0, time.UTC)
	if err := s.Decide(ctx, first.Tenant, first.CaseID, 1, open(t, s, first), utc); err != nil {
		t.Fatal(err)
	}
	*now = time.Date(2026, 11, 28, 11, 15, 0, 0, time.UTC)
	if err := s.Decide(ctx, second.Tenant, second.CaseID, 1, open(t, s, second), utc); !errors.Is(err, ErrOverCard) {
		t.Fatalf("the same day in UTC: %v", err)
	}
}

// A v2 block's nonce is taken once, for one pay: that pay may take it again (a retry shows its block again), another
// pay never; past a day it's dropped with the expired cases, long after its block stopped holding.
func TestACheckoutNonceIsOnePays(t *testing.T) {
	s, now := testStore(t)
	ctx := context.Background()
	tenant := "t_nonce_" + strings.ToLower(NewCaseID())
	if err := s.TakeNonce(ctx, tenant, "AAECAwQFBgcICQoLDA0ODw", "op-a"); err != nil {
		t.Fatal(err)
	}
	if err := s.TakeNonce(ctx, tenant, "AAECAwQFBgcICQoLDA0ODw", "op-a"); err != nil {
		t.Fatalf("the same pay again: %v", err)
	}
	if err := s.TakeNonce(ctx, tenant, "AAECAwQFBgcICQoLDA0ODw", "op-b"); !errors.Is(err, ErrNonceTaken) {
		t.Fatalf("another pay: %v", err)
	}
	// Another account's same nonce is its own.
	if err := s.TakeNonce(ctx, tenant+"x", "AAECAwQFBgcICQoLDA0ODw", "op-b"); err != nil {
		t.Fatalf("another account: %v", err)
	}
	*now = now.Add(25 * time.Hour)
	if _, err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.TakeNonce(ctx, tenant, "AAECAwQFBgcICQoLDA0ODw", "op-b"); err != nil {
		t.Fatalf("a day later, dropped: %v", err)
	}
}

// Two calls racing for one nonce: the same op's both take it, and of two ops
// exactly one does; the other is told it's taken, never left without an answer.
func TestARaceForANonceAnswersBothCalls(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		tenant := "t_race_" + strings.ToLower(NewCaseID())
		for _, ops := range [][2]string{{"op-a", "op-a"}, {"op-a", "op-b"}} {
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for j, op := range ops {
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs[j] = s.TakeNonce(ctx, tenant, fmt.Sprintf("nonce-%d-%s", i, ops[1]), op)
				}()
			}
			wg.Wait()
			taken := 0
			for _, err := range errs {
				switch {
				case err == nil:
					taken++
				case !errors.Is(err, ErrNonceTaken):
					t.Fatalf("round %d %v: %v", i, ops, err)
				}
			}
			if want := map[bool]int{true: 2, false: 1}[ops[0] == ops[1]]; taken != want {
				t.Fatalf("round %d %v: %d took it, want %d", i, ops, taken, want)
			}
		}
	}
}

// Purchases switched off (a kill switch, or the switches unread): an
// approved, executing case's card is declined at the live authorization, as
// any decline is written; switched back on, a new authorization is approved.
// Category: authority
// Attack: an incident's switch flipped while a card is already out, hoping the money still moves
func TestThePausedSwitchDeclinesAnApprovedCasesCard(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	executing(t, s, "pc_paused", "ic_paused")
	paused := true
	s.Paused = func(context.Context) bool { return paused }
	if a := s.Authorize(ctx, auth("iauth_p1", "ic_paused", 8570)); a.Approved || a.Reason != DeclinePaused {
		t.Fatalf("paused: %+v", a)
	}
	var approved bool
	var reason string
	if err := s.Pool.QueryRow(ctx, `SELECT approved, reason FROM purchase.authorizations WHERE authorization_id = 'iauth_p1'`).Scan(&approved, &reason); err != nil || approved || reason != DeclinePaused {
		t.Fatalf("the decline's row: %v %q %v", approved, reason, err)
	}
	paused = false
	if a := s.Authorize(ctx, auth("iauth_p2", "ic_paused", 8570)); !a.Approved {
		t.Fatalf("switched back on: %+v", a)
	}
}

// A case keeps the pay's served name from its opening, so its pay permit is
// bound to the name the relay checks; a case kept without one mints the plain name.
func TestACaseKeepsItsPaysServedName(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for _, tc := range []struct{ id, kept, want string }{{"pc_marked", "browse_pay_k3x9", "browse_pay_k3x9"}, {"pc_plain", "browse_pay", "browse_pay"}, {"pc_none", "", "browse_pay"}} {
		c := newCase(t, tc.id)
		open(t, s, c)
		page := PayPage{Audience: "https://planque.test/mcp/t/grt_1", URL: "https://shop.example/pay", Ref: "e7", Tool: tc.kept}
		if err := s.KeepOpening(ctx, c.Tenant, c.CaseID, c.Version, json.RawMessage(`{}`), page); err != nil {
			t.Fatal(err)
		}
		got, err := s.PageOf(ctx, c.Tenant, c.CaseID, c.Version)
		if err != nil || got != page {
			t.Fatalf("%s: kept %+v, read %+v %v", tc.id, page, got, err)
		}
		if got.PayTool() != tc.want {
			t.Errorf("%s: the pay permit's tool %q, want %q", tc.id, got.PayTool(), tc.want)
		}
	}
}

// Invariant: a total over a week or a month bounds the purchases of its last days, whoever decided them
// Category: money
// Attack: a week's total is spent day after day, or on both sides of the 1st; two purchases take the last room at once; an
// ended purchase keeps the room it took
// Refused: past the total nothing is decided by the Card; where it asks above a figure the case stays held, its owner's yes
// goes through and is counted, and where it doesn't, not even that yes does
func TestATotalOverDaysBoundsWhatACardDecides(t *testing.T) {
	ctx := context.Background()
	card := CardRef{ID: "card_9f2c", Version: 4}
	// The contract's case is €86.20 (8620 at most): two fit in 17500, three don't.
	for _, c := range []struct {
		name string
		days int
		with func(*Limits)
	}{
		{"a week", 7, func(l *Limits) { l.PerWeek = 17500 }},
		{"a month", 30, func(l *Limits) { l.PerMonth = 17500 }},
	} {
		for _, asks := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, asks past it: %v", c.name, asks), func(t *testing.T) {
				s, now := testStore(t)
				start := *now
				l := Limits{Categories: []string{"5943"}}
				c.with(&l)
				past := ErrOverCard
				if asks {
					l.AloneUpTo, past = 9000, ErrOutsideLimits
				}
				decide := func(id, by string) error {
					pc := newCase(t, id)
					return s.Decide(ctx, pc.Tenant, pc.CaseID, 1, open(t, s, pc), Decision{By: by, Signature: "sig", Card: card, Limits: l})
				}
				if err := decide("pc_1", ByCardLimits); err != nil {
					t.Fatal(err)
				}
				*now = start.AddDate(0, 0, c.days-1) // the last day the first still counts
				if err := decide("pc_2", ByCardLimits); err != nil {
					t.Fatal(err)
				}
				if err := decide("pc_3", ByCardLimits); !errors.Is(err, past) {
					t.Fatalf("past the total: %v", err)
				}
				var state string
				if err := s.Pool.QueryRow(ctx, `SELECT state FROM purchase.cases WHERE case_id = 'pc_3'`).Scan(&state); err != nil || state != StateHeld {
					t.Fatalf("the case past the total: %q %v", state, err)
				}
				err := decide("pc_4", ByOwner)
				if asks && err != nil || !asks && !errors.Is(err, ErrOverCard) {
					t.Fatalf("its owner's yes past the total: %v", err)
				}
				*now = start.AddDate(0, 0, c.days) // the first counts no more, and the owner's own does
				err = decide("pc_5", ByCardLimits)
				if asks && !errors.Is(err, past) || !asks && err != nil {
					t.Fatalf("once the first is out of its days: %v", err)
				}
			})
		}
	}
	s, _ := testStore(t)
	l := Limits{Categories: []string{"5943"}, AloneUpTo: 9000, PerWeek: 9000}
	a, b := newCase(t, "pc_a"), newCase(t, "pc_b")
	da, db := open(t, s, a), open(t, s, b)
	errs := make(chan error, 2)
	for c, d := range map[string]string{a.CaseID: da, b.CaseID: db} {
		go func() {
			errs <- s.Decide(ctx, a.Tenant, c, 1, d, Decision{By: ByCardLimits, Card: card, Limits: l})
		}()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrOutsideLimits) {
		t.Fatalf("two at once for the last room: %v, %v", first, second)
	}
}
