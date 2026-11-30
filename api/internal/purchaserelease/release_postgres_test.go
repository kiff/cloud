package purchaserelease_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/purchaserelease"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

var base = time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)

func rig(t *testing.T, tenantID string, countLimit int64) (*pgxpool.Pool, *mandate.PostgresStore, mandate.Mandate) {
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
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := mandate.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := purchase.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ($1, $1, $1) ON CONFLICT (id) DO NOTHING`, tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM purchase.cases WHERE tenant_id = $1`, `DELETE FROM purchase.authorizations WHERE tenant_id = $1`,
			`DELETE FROM purchase.card_events WHERE tenant_id = $1`, `DELETE FROM cloud_meta.tenants WHERE id = $1`} {
			_, _ = pool.Exec(context.Background(), q, tenantID)
		}
	})
	s := mandate.NewPostgresStore(pool)
	m := mandate.Mandate{ID: "card-buy-" + tenantID, TenantID: tenantID, Subject: "agent://buyer", Domain: "shop", Environment: "prod",
		Grants: []mandate.Grant{{Action: "BROWSE_PAY"}},
		Aggregates: []mandate.Aggregate{
			{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: countLimit, Window: mandate.WindowCalendarDay},
			{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Limit: 100000, Window: mandate.WindowCalendarDay}},
		ValidFrom: base.Add(-24 * time.Hour), ValidUntil: base.Add(24 * time.Hour)}
	if err := s.Issue(ctx, m, "owner"); err != nil {
		t.Fatal(err)
	}
	return pool, s, m
}

func pay(t *testing.T, s *mandate.PostgresStore, tenantID, proposal string) {
	t.Helper()
	payAt(t, s, tenantID, proposal, base)
}

func payAt(t *testing.T, s *mandate.PostgresStore, tenantID, proposal string, when time.Time) {
	t.Helper()
	a := mandate.NewAuthorizer(s, nil, func() time.Time { return when })
	d, err := a.Authorize(context.Background(), tenantID, proposal, mandate.Request{Subject: "agent://buyer", Domain: "shop", Environment: "prod",
		Action: "BROWSE_PAY", Parameters: map[string]int64{"amount": 250}})
	if err != nil || !d.Allowed() {
		t.Fatalf("%s: %+v %v", proposal, d, err)
	}
}

// caseOf writes a purchase case's version as the store keeps it: its state,
// why it ended, and the card issued for it, if any.
func caseOf(t *testing.T, pool *pgxpool.Pool, tenantID, proposal string, version int, state, ended, card string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO purchase.cases (tenant_id, case_id, version, digest, body, state, ended, card_id, currency, max_amount, issued_card, created_at, updated_at)
		VALUES ($1, $2, $3, 'd', '{}', $4, $5, 'card-buy', 'EUR', 250, $6, $7, $7)`,
		tenantID, purchase.CaseIDFor(tenantID, proposal), version, state, ended, card, base); err != nil {
		t.Fatal(err)
	}
}

func released(t *testing.T, s *mandate.PostgresStore, tenantID string, proposals ...string) map[string]bool {
	t.Helper()
	got, err := s.ReleasedProposals(context.Background(), tenantID, proposals)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A purchase's draw comes back only when its case ended with nothing able to
// move: latest version refused, expired or not bought, no card ever issued,
// nothing on its settlement. Anything else keeps it: a card issued (an issuer
// charge or force capture stays possible), a case still open, a version
// superseded by one still held, an authorization on record, or no case at all.
// Category: authority
// Attack: free a Card's daily count with purchases that could still move money, or with calls that weren't purchases
func TestOnlyAPurchaseWithNothingAbleToMoveGivesItsDrawBack(t *testing.T) {
	const tn = "release-sweep"
	pool, s, _ := rig(t, tn, 20)
	ps := []string{"op-expired", "op-carded", "op-held", "op-superseded", "op-authorized", "op-no-case", "op-refused"}
	for _, p := range ps {
		pay(t, s, tn, p)
	}
	caseOf(t, pool, tn, "op-expired", 1, purchase.StateExpired, "not_used_in_time", "")
	caseOf(t, pool, tn, "op-refused", 1, purchase.StateRefused, "owner_declined", "")
	caseOf(t, pool, tn, "op-carded", 1, purchase.StateNotBought, "pay_failed", "ic_1")
	caseOf(t, pool, tn, "op-held", 1, purchase.StateHeld, "", "")
	caseOf(t, pool, tn, "op-superseded", 1, purchase.StateSuperseded, "", "")
	caseOf(t, pool, tn, "op-superseded", 2, purchase.StateHeld, "", "")
	caseOf(t, pool, tn, "op-authorized", 1, purchase.StateNotBought, "pay_failed", "")
	if _, err := pool.Exec(context.Background(), `INSERT INTO purchase.authorizations (authorization_id, tenant_id, case_id, version, approved, reason, amount, at)
		VALUES ('iauth_1', $1, $2, 1, false, 'declined', 250, $3)`, tn, purchase.CaseIDFor(tn, "op-authorized"), base); err != nil {
		t.Fatal(err)
	}
	// Generic no-effect evidence (a gateway outcome, the agent's reconcile)
	// for a pay that opened a purchase releases nothing, even its amount: a
	// card issued can still be charged.
	for _, p := range []string{"op-carded", "op-expired"} {
		if rs, err := s.ReleaseEffects(context.Background(), mandate.NoEffectEvidence{TenantID: tn, ProposalID: p, Subject: "agent://buyer",
			Action: "BROWSE_PAY", Source: "gateway:terminal-no-effect-v1", EvidenceID: "outcome-" + p, Reason: "provider refused before any effect",
			At: base.Add(30 * time.Second)}); err != nil || len(rs) != 0 {
			t.Fatalf("%s: a generic outcome released a purchase's draw: %v %v", p, rs, err)
		}
	}
	sw := purchaserelease.Sweep{Pool: pool, Purchases: &purchase.Store{Pool: pool}, Cards: s, Now: func() time.Time { return base.Add(time.Minute) }}
	n, err := sw.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := released(t, s, tn, ps...)
	want := map[string]bool{"op-expired": true, "op-refused": true}
	if n != 2 || len(got) != 2 || !got["op-expired"] || !got["op-refused"] {
		t.Fatalf("released %d: %v, want %v", n, got, want)
	}
	// Run again: nothing more, and the same two.
	if n, err := sw.Run(context.Background()); err != nil || n != 0 {
		t.Fatalf("a second sweep released %d (%v)", n, err)
	}
	// The superseded case's newer version ends empty: now it's released, once.
	if _, err := pool.Exec(context.Background(), `UPDATE purchase.cases SET state = 'expired' WHERE tenant_id = $1 AND case_id = $2 AND version = 2`,
		tn, purchase.CaseIDFor(tn, "op-superseded")); err != nil {
		t.Fatal(err)
	}
	if n, err := sw.Run(context.Background()); err != nil || n != 1 || !released(t, s, tn, "op-superseded")["op-superseded"] {
		t.Fatalf("the superseded case's last version ended empty: released %d (%v)", n, err)
	}
	// The Card's count is back by exactly the three released.
	m, _ := s.List(context.Background(), tn)
	b, err := mandate.ReadLimitBalance(context.Background(), s, tn, m[0], m[0].Aggregates[0], base.Add(2*time.Minute), "")
	if err != nil || b.Gross != 7 || b.Released != 3 || b.Net != 4 {
		t.Fatalf("count balance %+v (%v)", b, err)
	}
}

// A Card gets at most PerCount × its count limit of purchase releases in a
// day: a shop failing every checkout on purpose can't loop the room back.
// Category: authority
// Attack: a checkout that always ends unbought, retried to turn the Card's daily count into an unlimited one
func TestPurchaseReleasesAreCappedPerCard(t *testing.T) {
	const tn = "release-cap"
	pool, s, _ := rig(t, tn, 1)
	total := 0
	for i := 0; i < purchaserelease.PerCount+2; i++ {
		p := fmt.Sprintf("op-loop-%d", i)
		at := base.Add(time.Duration(i) * 2 * time.Minute)
		payAt(t, s, tn, p, at) // allowed each time only because the last one came back
		sw := purchaserelease.Sweep{Pool: pool, Purchases: &purchase.Store{Pool: pool}, Cards: s, Now: func() time.Time { return at.Add(time.Minute) }}
		caseOf(t, pool, tn, p, 1, purchase.StateExpired, "not_used_in_time", "")
		n, err := sw.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		total += n
		if i >= purchaserelease.PerCount-1 && n == 0 {
			break
		}
	}
	if total != purchaserelease.PerCount {
		t.Fatalf("released %d, want the cap %d", total, purchaserelease.PerCount)
	}
}

// What the sweep found ended with nothing moved is read again inside the
// release's own transaction, every version locked: a card issued, or the case
// moved on, between the first read and the write releases nothing.
// Category: authority
// Attack: a card issued for the case between the sweep's read and its release, so its room comes back while it can be charged
func TestTheReleaseReadsTheCaseAgainInItsOwnTransaction(t *testing.T) {
	const tn = "release-recheck"
	pool, s, _ := rig(t, tn, 20)
	pay(t, s, tn, "op-raced")
	caseOf(t, pool, tn, "op-raced", 1, purchase.StateExpired, "not_used_in_time", "")
	sw := purchaserelease.Sweep{Pool: pool, Purchases: &purchase.Store{Pool: pool}, Cards: s, Now: func() time.Time { return base.Add(time.Minute) }}
	raced := purchaserelease.WithBeforeRecheck(sw, func() {
		if _, err := pool.Exec(context.Background(), `UPDATE purchase.cases SET issued_card = 'ic_late' WHERE tenant_id = $1 AND case_id = $2`,
			tn, purchase.CaseIDFor(tn, "op-raced")); err != nil {
			t.Error(err)
		}
	})
	if n, err := raced.Run(context.Background()); err != nil || n != 0 || released(t, s, tn, "op-raced")["op-raced"] {
		t.Fatalf("released %d (%v) over a card issued before the write", n, err)
	}
	// With nothing changed, the same case is released once.
	if _, err := pool.Exec(context.Background(), `UPDATE purchase.cases SET issued_card = '' WHERE tenant_id = $1`, tn); err != nil {
		t.Fatal(err)
	}
	if n, err := sw.Run(context.Background()); err != nil || n != 1 {
		t.Fatalf("released %d (%v)", n, err)
	}
}
