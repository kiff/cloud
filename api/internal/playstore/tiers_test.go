package playstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: on Google Play, Solo Plus is applied only while the solo_tiers switch is on, and never acknowledged before (so Play
// refunds it); an upgrade by a linked purchase token moves the account to the new token and tier, and the replaced token's late
// end never takes the tier, or the plan, back.
// Category: money
// Attack: a Plus bought before the owner's yes kept and acknowledged; the replaced Solo token's expiry dropping a Plus account
// back to no plan mid-period
func TestATierThroughGooglePlay(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	on := false
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithTiers(func(context.Context) bool { return on })
	b := playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return now })
	var plus string
	for _, tr := range r.catalog.Tiers {
		if tr.ID == "plus" {
			plus = tr.GoogleProduct
		}
	}
	id, token := r.account(t, nil)
	end := now.AddDate(0, 1, 0)

	r.play.SetSubscription("plus-early", playstoretest.Subscription(plus, playstore.StateActive, token, now, end))
	if _, err := b.Purchased(ctx, plus, "plus-early", appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrUnknownProduct) {
		t.Fatalf("plus while off: %v", err)
	}
	if r.play.Acks("plus-early") != 0 || tenant.PlanFor(r.get(t, id)).Canonical == tenant.PlanSolo {
		t.Fatal("a plus while off was acknowledged or applied")
	}

	on = true
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now.Add(-time.Minute), end))
	if out, err := b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("solo: %+v %v", out, err)
	}
	// The upgrade, CHARGE_FULL_PRICE: a new token linked to Solo's, a full new period from now (Solo's unused value as extra time).
	// It applies at once, though the period start KIFF derives (the expiry less a month) is ten days ahead: Play gives no real
	// start, so the app's not-yet-started check is Apple's alone.
	up := playstoretest.Subscription(plus, playstore.StateActive, token, now.AddDate(0, 0, 10), now.AddDate(0, 1, 10))
	up["linkedPurchaseToken"] = "solo-1"
	r.play.SetSubscription("plus-1", up)
	if out, err := b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" || !out.Acknowledged {
		t.Fatalf("upgrade: %+v %v", out, err)
	}
	got := r.get(t, id)
	if tenant.SoloTierOf(got) != tenant.TierPlus || got.Metadata[playstore.MetaPurchaseToken] != "plus-1" {
		t.Fatalf("upgraded: %v", got.Metadata)
	}
	if _, to := tenant.Period(got, now.AddDate(0, 0, 11)); meter.SoloIncludedIn(got, to) != meter.SoloPlusIncludedCredits {
		t.Fatalf("the period's credits: %d", meter.SoloIncludedIn(got, to))
	}
	// Solo's replaced token expires late: ignored.
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateExpired, token, now.Add(-time.Minute), now.AddDate(0, 0, 10)))
	if _, err := b.Notify(ctx, subNote("solo-1", 13)); err != nil {
		t.Logf("the replaced token's expiry: %v", err)
	}
	got = r.get(t, id)
	if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.SoloTierOf(got) != tenant.TierPlus {
		t.Fatalf("the replaced token took the plan back: %s %q", tenant.PlanFor(got).Canonical, tenant.SoloTierOf(got))
	}
}
