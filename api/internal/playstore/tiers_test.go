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

// Invariant: a Google Play downgrade made with ReplacementMode.DEFERRED keeps the tier paid for until its period ends, and
// the lower tier applies from the renewal on: the app's purchase of the new product is applied as what Play entitles now,
// in either line item order, and the replaced token's end never takes the plan back.
// Category: money
// Attack: the deferred purchase refused as an unknown product (the app shows a failure for a change Play made); Max kept
// after the renewal while Play bills Plus, or Plus applied at once on a period paid for at Max.
func TestAPlayDeferredDowngradeKeepsTheTierUntilTheRenewal(t *testing.T) {
	for _, newFirst := range []bool{false, true} {
		ctx := context.Background()
		r := newRig(t)
		clock := now
		p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
			WithTiers(func(context.Context) bool { return true })
		b := playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
		products := map[string]string{}
		for _, tr := range r.catalog.Tiers {
			products[tr.ID] = tr.GoogleProduct
		}
		plus, maxP := products["plus"], products["max"]
		id, token := r.account(t, nil)
		end := now.AddDate(0, 1, 0)
		r.play.SetSubscription("max-1", playstoretest.Subscription(maxP, playstore.StateActive, token, now.Add(-time.Minute), end))
		if out, err := b.Purchased(ctx, maxP, "max-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
			t.Fatalf("max: %+v %v", out, err)
		}

		// The downgrade, ten days in, as Play documents it: a new token linked to Max's, with Max (renewal off, ending
		// with the paid period, the change pending) and Plus (no expiry until it starts). Max's token reads as expired.
		clock = now.AddDate(0, 0, 10)
		items := func(maxEnds time.Time, pending bool, plusEnds time.Time) []any {
			old := map[string]any{"productId": maxP, "expiryTime": maxEnds.UTC().Format(time.RFC3339Nano), "autoRenewingPlan": map[string]any{"autoRenewEnabled": false}}
			if pending {
				old["deferredItemReplacement"] = map[string]any{"productId": plus}
			}
			next := map[string]any{"productId": plus, "autoRenewingPlan": map[string]any{"autoRenewEnabled": true}}
			if !plusEnds.IsZero() {
				next["expiryTime"] = plusEnds.UTC().Format(time.RFC3339Nano)
			}
			if newFirst {
				return []any{next, old}
			}
			return []any{old, next}
		}
		deferred := playstoretest.Subscription(maxP, playstore.StateActive, token, clock, end)
		deferred["linkedPurchaseToken"], deferred["lineItems"] = "max-1", items(end, true, time.Time{})
		r.play.SetSubscription("plus-1", deferred)
		r.play.SetSubscription("max-1", playstoretest.Subscription(maxP, playstore.StateExpired, token, now.Add(-time.Minute), clock))
		// The replaced token's end, first: Max stays.
		if _, err := b.Notify(ctx, subNote("max-1", playstore.SubExpired)); err != nil {
			t.Fatalf("the replaced token's end: %v", err)
		}
		if got := r.get(t, id); tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.SoloTierOf(got) != tenant.TierMax {
			t.Fatalf("new first %v: the replaced token took Max back: %s %q", newFirst, tenant.PlanFor(got).Canonical, tenant.SoloTierOf(got))
		}
		// Play documents no product its acknowledgement of this token takes. Under neither: an error, so the app or Pub/Sub
		// tries again, never a purchase taken as acknowledged that Play refunds in three days.
		r.play.AcknowledgeAs("plus-1", "-")
		if out, err := b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err == nil || out.Acknowledged || r.play.Acks("plus-1") != 0 {
			t.Fatalf("new first %v: acknowledged under neither: %+v %v", newFirst, out, err)
		}
		// Under the product kept until the period ends (Max, the first tried), or under the new one only (the one the
		// app bought, tried next): either way read back acknowledged, once.
		if newFirst {
			r.play.AcknowledgeAs("plus-1", plus)
		} else {
			r.play.AcknowledgeAs("plus-1", "")
		}
		// The app sends what it bought, Plus: applied as Max until the paid period ends, and acknowledged.
		out, err := b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id})
		if err != nil || out.Action != "solo" || !out.Acknowledged || r.play.Acks("plus-1") != 1 {
			t.Fatalf("new first %v: the deferred purchase: %+v %v", newFirst, out, err)
		}
		got := r.get(t, id)
		if tenant.SoloTierOf(got) != tenant.TierMax || got.Metadata[playstore.MetaPurchaseToken] != "plus-1" || got.Metadata[playstore.MetaExpiresAt] != end.Format(time.RFC3339) {
			t.Fatalf("new first %v: until the renewal: %v", newFirst, got.Metadata)
		}
		// The change Play scheduled, kept for the offering: Plus, at the end of the period paid for.
		if tier, at, ok := tenant.SoloTierNext(got, clock); !ok || tier != tenant.TierPlus || !at.Equal(end.Truncate(time.Second)) {
			t.Fatalf("new first %v: the scheduled change: %q %v %v (%v)", newFirst, tier, at, ok, got.Metadata[tenant.MetadataKeySoloTierNext])
		}
		// Its notification again (SUBSCRIPTION_PURCHASED): the same.
		if _, err := b.Notify(ctx, subNote("plus-1", playstore.SubPurchased)); err != nil || tenant.SoloTierOf(r.get(t, id)) != tenant.TierMax {
			t.Fatalf("new first %v: the deferred purchase's notification: %v %q", newFirst, err, tenant.SoloTierOf(r.get(t, id)))
		}

		// The renewal: Max's item has ended, Plus's period runs. Plus from Max's end, and Max for the period before it.
		clock = end.Add(time.Minute)
		next := end.AddDate(0, 1, 0)
		renewed := playstoretest.Subscription(maxP, playstore.StateActive, token, end, next)
		renewed["linkedPurchaseToken"], renewed["lineItems"], renewed["acknowledgementState"] = "max-1", items(end, false, next), playstore.AckDone
		r.play.SetSubscription("plus-1", renewed)
		if _, err := b.Notify(ctx, subNote("plus-1", playstore.SubRenewed)); err != nil {
			t.Fatalf("new first %v: the renewal: %v", newFirst, err)
		}
		got = r.get(t, id)
		if tenant.SoloTierOf(got) != tenant.TierPlus || got.Metadata[playstore.MetaExpiresAt] != next.Format(time.RFC3339) {
			t.Fatalf("new first %v: after the renewal: %v", newFirst, got.Metadata)
		}
		if tenant.SoloTierIn(got, end) != tenant.TierMax || tenant.SoloTierIn(got, next) != tenant.TierPlus {
			t.Fatalf("new first %v: the tier history: %v", newFirst, got.Metadata[tenant.MetadataKeySoloTierHistory])
		}
		// Applied at the renewal: nothing is scheduled any more.
		if _, scheduled := got.Metadata[tenant.MetadataKeySoloTierNext]; scheduled {
			t.Fatalf("new first %v: still scheduled after the renewal: %v", newFirst, got.Metadata[tenant.MetadataKeySoloTierNext])
		}
	}
}
