package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

func purchaseEvidence(tenant, prop string, at time.Time, source string) mandate.NoEffectEvidence {
	r := refund(100)
	return mandate.NoEffectEvidence{TenantID: tenant, ProposalID: prop, Subject: r.Subject, Action: r.Action, At: at,
		Source: source, EvidenceID: "pc_case@v1", Reason: "nothing was bought: expired (not used in time)", Attempts: true}
}

// A purchase whose case ended with nothing able to move gives back its
// attempt too ("2 a day"), not only its amount; no other source can.
// Category: authority
// Attack: a caller claims attempts back with another source's evidence, to reset a Card's daily count
func testPurchaseReleaseGivesBackTheAttempt(t *testing.T, s mandate.Store, tenant string) {
	t.Helper()
	ctx := context.Background()
	m := homeCard("purchase-room", 50000, 100000)
	m.TenantID = tenant
	m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 2, Window: mandate.WindowCalendarDay})
	if err := s.Issue(ctx, m, "owner"); err != nil {
		t.Fatal(err)
	}
	auth := mandate.NewAuthorizer(s, nil, at(base))
	for _, p := range []string{"pay-1", "pay-2"} {
		if d, err := auth.Authorize(ctx, tenant, p, refund(100)); err != nil || !d.Allowed() {
			t.Fatal(p, d, err)
		}
	}
	if d, err := auth.Authorize(ctx, tenant, "pay-3", refund(100)); err != nil || d.Allowed() {
		t.Fatal("a third in a day of two", d, err)
	}
	rs := s.(mandate.EffectReleaseStore)
	if _, err := rs.ReleaseEffects(ctx, purchaseEvidence(tenant, "pay-1", base.Add(time.Second), "gateway:terminal-no-effect-v1")); err == nil {
		t.Fatal("another source gave back an attempt")
	}
	if _, err := rs.ReleaseEffects(ctx, purchaseEvidence(tenant, "pay-1", base.Add(time.Second), mandate.SourcePurchaseNothingMoved)); err != nil {
		t.Fatal(err)
	}
	auth = mandate.NewAuthorizer(s, nil, at(base.Add(2*time.Second)))
	if d, err := auth.Authorize(ctx, tenant, "pay-4", refund(100)); err != nil || !d.Allowed() {
		t.Fatal("the released purchase's attempt didn't come back", d, err)
	}
	if d, err := auth.Authorize(ctx, tenant, "pay-5", refund(100)); err != nil || d.Allowed() {
		t.Fatal("one release gave back more than one attempt", d, err)
	}
	// Released twice: the first evidence stands, nothing more comes back.
	if _, err := rs.ReleaseEffects(ctx, purchaseEvidence(tenant, "pay-1", base.Add(3*time.Second), mandate.SourcePurchaseNothingMoved)); err != nil {
		t.Fatal(err)
	}
	if d, err := auth.Authorize(ctx, tenant, "pay-6", refund(100)); err != nil || d.Allowed() {
		t.Fatal("a second release of the same purchase gave room again", d, err)
	}
}

func TestPurchaseReleaseGivesBackTheAttempt(t *testing.T) {
	testPurchaseReleaseGivesBackTheAttempt(t, mandate.NewMemoryStore(), tenantID)
}

func TestPostgres_PurchaseReleaseGivesBackTheAttempt(t *testing.T) {
	p := requirePostgres(t)
	seedTenant(t, p, "purchase-release")
	testPurchaseReleaseGivesBackTheAttempt(t, mandate.NewPostgresStore(p), "purchase-release")
}
