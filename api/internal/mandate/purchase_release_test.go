package mandate_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

func purchaseEvidence(tenant, prop string, at time.Time, source string) mandate.NoEffectEvidence {
	r := refund(100)
	if source == mandate.SourcePurchaseNothingMoved {
		return mandate.PurchaseNothingMoved(tenant, prop, r.Subject, r.Action, "pc_case@v1", "nothing was bought: expired (not used in time)", at)
	}
	// Any other evidence, even one naming the purchase source as a string.
	return mandate.NoEffectEvidence{TenantID: tenant, ProposalID: prop, Subject: r.Subject, Action: r.Action, At: at,
		Source: source, EvidenceID: "pc_case@v1", Reason: "nothing was bought"}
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
	// The purchase source as a free string, not the sweep's evidence: refused.
	forged := mandate.NoEffectEvidence{TenantID: tenant, ProposalID: "pay-1", Subject: refund(100).Subject, Action: refund(100).Action,
		At: base.Add(time.Second), Source: mandate.SourcePurchaseNothingMoved, EvidenceID: "x", Reason: "x"}
	if _, err := rs.ReleaseEffects(ctx, forged); err == nil {
		t.Fatal("a forged purchase source was taken as the sweep's evidence")
	}
	// Another source gives back no attempt (this Card counts attempts only).
	if _, err := rs.ReleaseEffects(ctx, purchaseEvidence(tenant, "pay-1", base.Add(time.Second), "gateway:terminal-no-effect-v1")); err != nil {
		t.Fatal(err)
	}
	if d, err := mandate.NewAuthorizer(s, nil, at(base.Add(time.Second))).Authorize(ctx, tenant, "pay-3b", refund(100)); err != nil || d.Allowed() {
		t.Fatal("another source gave back an attempt", d, err)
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

// Only the purchase sweep builds the evidence that gives a purchase's draws
// back: no handler, gateway path or reconcile can, whatever it passes.
// Category: authority
// Attack: an agent-callable path builds the purchase sweep's evidence to free a Card's count
func TestOnlyThePurchaseSweepBuildsPurchaseEvidence(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		slash := filepath.ToSlash(path)
		if strings.Contains(slash, "internal/mandate/") || strings.Contains(slash, "internal/purchaserelease/") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "PurchaseNothingMoved(") {
			t.Errorf("%s builds the purchase sweep's evidence", slash)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
