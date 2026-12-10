package playstore_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: a deferred downgrade keeps the paid Plus period's start when that period is longer than a month: Play's upgrade
// (CHARGE_FULL_PRICE) adds the old plan's unused value to it as extra time
// Category: money
// Attack: the period's start taken as a month before its expiry lands after the upgrade, so the credits Plus used before the
// change come back
// Refused: nothing refused: the downgrade is applied as Plus until the period paid for ends
func TestAPlayDeferredDowngradeAfterAnUpgradeWithExtraTime(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	clock := now
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTiers(func(context.Context) bool { return true })
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
	var plus string
	for _, tr := range r.catalog.Tiers {
		if tr.ID == "plus" {
			plus = tr.GoogleProduct
		}
	}
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	balance := func(at time.Time, runs []used) meter.Balance { return balanceAt(t, r.tenants, r.ledger, id, at, runs) }

	end := now.AddDate(0, 1, 0)
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end))
	if out, err := r.b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("Solo: %+v %v", out, err)
	}
	runs := []used{{now.AddDate(0, 0, 2), 300}}
	clock = now.AddDate(0, 0, 3)
	r.play.SetProduct("bot.tafs.credits.500", "pack-1", playstoretest.Product(token, clock))
	if _, err := r.b.Purchased(ctx, "bot.tafs.credits.500", "pack-1", appstore.Caller{TenantID: id}); err != nil {
		t.Fatalf("a 500-credit pack: %v", err)
	}
	wantBalance(t, "Solo, 300 used, a pack", balance(now.AddDate(0, 0, 5), runs), tenant.TierSolo, meter.SoloIncludedCredits, 300, 500)

	// The upgrade, ten days in (CHARGE_FULL_PRICE): a new token linked to Solo's, a full period from now. Solo's unused credits
	// end with its period; the pack stays.
	up := now.AddDate(0, 0, 10)
	clock = up
	upgrade := playstoretest.Subscription(plus, playstore.StateActive, token, up, up.AddDate(0, 1, 5))
	upgrade["linkedPurchaseToken"] = "solo-1"
	r.play.SetSubscription("plus-1", upgrade)
	if out, err := r.b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the upgrade: %+v %v", out, err)
	}
	wantBalance(t, "upgraded to Plus", balance(up.AddDate(0, 0, 1), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 0, 500)
	runs = append(runs, used{up.AddDate(0, 0, 2), 1000})
	wantBalance(t, "Plus, 1000 used", balance(up.AddDate(0, 0, 3), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	// The downgrade, five days into Plus, DEFERRED: a new token linked to Plus's, with Plus (renewal off, ending with the period
	// paid for, the change pending) and Solo (no expiry until it starts).
	renew := up.AddDate(0, 1, 5)
	clock = up.AddDate(0, 0, 5)
	items := func(pending bool, soloEnds time.Time) []any {
		old := map[string]any{"productId": plus, "expiryTime": renew.UTC().Format(time.RFC3339Nano), "autoRenewingPlan": map[string]any{"autoRenewEnabled": false}}
		if pending {
			old["deferredItemReplacement"] = map[string]any{"productId": r.solo}
		}
		next := map[string]any{"productId": r.solo, "autoRenewingPlan": map[string]any{"autoRenewEnabled": true}}
		if !soloEnds.IsZero() {
			next["expiryTime"] = soloEnds.UTC().Format(time.RFC3339Nano)
		}
		return []any{old, next}
	}
	deferred := playstoretest.Subscription(plus, playstore.StateActive, token, clock, renew)
	deferred["linkedPurchaseToken"], deferred["lineItems"] = "plus-1", items(true, time.Time{})
	r.play.SetSubscription("solo-2", deferred)
	if out, err := r.b.Purchased(ctx, r.solo, "solo-2", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the deferred downgrade: %+v %v", out, err)
	}
	r.play.SetSubscription("plus-1", playstoretest.Subscription(plus, playstore.StateExpired, token, up, clock))
	if _, err := r.b.Notify(ctx, subNote("plus-1", playstore.SubExpired)); err != nil {
		t.Fatalf("the replaced token's end: %v", err)
	}
	wantBalance(t, "a downgrade chosen", balance(up.AddDate(0, 0, 6), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)
	wantBalance(t, "Plus's last hour", balance(renew.Add(-time.Hour), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	clock = renew.Add(time.Minute)
	renewed := playstoretest.Subscription(plus, playstore.StateActive, token, renew, renew.AddDate(0, 1, 0))
	renewed["linkedPurchaseToken"], renewed["lineItems"], renewed["acknowledgementState"] = "plus-1", items(false, renew.AddDate(0, 1, 0)), playstore.AckDone
	r.play.SetSubscription("solo-2", renewed)
	if _, err := r.b.Notify(ctx, subNote("solo-2", playstore.SubRenewed)); err != nil {
		t.Fatalf("the renewal at Solo: %v", err)
	}
	wantBalance(t, "Solo again", balance(renew.Add(time.Hour), runs), tenant.TierSolo, meter.SoloIncludedCredits, 0, 500)
}

// Invariant: a deferred downgrade keeps the paid Plus period's start when that period is shorter than a month: a licence
// tester's periods renew every five minutes
// Category: money
// Attack: the period's start taken as a month before its expiry reaches back before the upgrade, so Solo's runs count against
// Plus
// Refused: nothing refused: the downgrade is applied as Plus until the period paid for ends
func TestAPlayDeferredDowngradeOnALicenceTestersFiveMinutePeriods(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	clock := now
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTiers(func(context.Context) bool { return true })
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
	var plus string
	for _, tr := range r.catalog.Tiers {
		if tr.ID == "plus" {
			plus = tr.GoogleProduct
		}
	}
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	balance := func(at time.Time, runs []used) meter.Balance { return balanceAt(t, r.tenants, r.ledger, id, at, runs) }

	end := now.Add(5 * time.Minute)
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end))
	if out, err := r.b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("Solo: %+v %v", out, err)
	}
	runs := []used{{now.Add(time.Minute), 300}}
	clock = now.Add(2 * time.Minute)
	r.play.SetProduct("bot.tafs.credits.500", "pack-1", playstoretest.Product(token, clock))
	if _, err := r.b.Purchased(ctx, "bot.tafs.credits.500", "pack-1", appstore.Caller{TenantID: id}); err != nil {
		t.Fatalf("a 500-credit pack: %v", err)
	}
	wantBalance(t, "Solo, 300 used, a pack", balance(now.Add(3*time.Minute), runs), tenant.TierSolo, meter.SoloIncludedCredits, 300, 500)

	// The upgrade, ten days in (CHARGE_FULL_PRICE): a new token linked to Solo's, a full period from now. Solo's unused credits
	// end with its period; the pack stays.
	up := now.Add(4 * time.Minute)
	clock = up
	upgrade := playstoretest.Subscription(plus, playstore.StateActive, token, up, up.Add(5*time.Minute))
	upgrade["linkedPurchaseToken"] = "solo-1"
	r.play.SetSubscription("plus-1", upgrade)
	if out, err := r.b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the upgrade: %+v %v", out, err)
	}
	wantBalance(t, "upgraded to Plus", balance(up.Add(30*time.Second), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 0, 500)
	runs = append(runs, used{up.Add(time.Minute), 1000})
	wantBalance(t, "Plus, 1000 used", balance(up.Add(90*time.Second), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	// The downgrade, five days into Plus, DEFERRED: a new token linked to Plus's, with Plus (renewal off, ending with the period
	// paid for, the change pending) and Solo (no expiry until it starts).
	renew := up.Add(5 * time.Minute)
	clock = up.Add(2 * time.Minute)
	items := func(pending bool, soloEnds time.Time) []any {
		old := map[string]any{"productId": plus, "expiryTime": renew.UTC().Format(time.RFC3339Nano), "autoRenewingPlan": map[string]any{"autoRenewEnabled": false}}
		if pending {
			old["deferredItemReplacement"] = map[string]any{"productId": r.solo}
		}
		next := map[string]any{"productId": r.solo, "autoRenewingPlan": map[string]any{"autoRenewEnabled": true}}
		if !soloEnds.IsZero() {
			next["expiryTime"] = soloEnds.UTC().Format(time.RFC3339Nano)
		}
		return []any{old, next}
	}
	deferred := playstoretest.Subscription(plus, playstore.StateActive, token, clock, renew)
	deferred["linkedPurchaseToken"], deferred["lineItems"] = "plus-1", items(true, time.Time{})
	r.play.SetSubscription("solo-2", deferred)
	if out, err := r.b.Purchased(ctx, r.solo, "solo-2", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the deferred downgrade: %+v %v", out, err)
	}
	r.play.SetSubscription("plus-1", playstoretest.Subscription(plus, playstore.StateExpired, token, up, clock))
	if _, err := r.b.Notify(ctx, subNote("plus-1", playstore.SubExpired)); err != nil {
		t.Fatalf("the replaced token's end: %v", err)
	}
	wantBalance(t, "a downgrade chosen", balance(up.Add(150*time.Second), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)
	wantBalance(t, "Plus's last hour", balance(renew.Add(-time.Second), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	clock = renew.Add(time.Minute)
	renewed := playstoretest.Subscription(plus, playstore.StateActive, token, renew, renew.Add(5*time.Minute))
	renewed["linkedPurchaseToken"], renewed["lineItems"], renewed["acknowledgementState"] = "plus-1", items(false, renew.Add(5*time.Minute)), playstore.AckDone
	r.play.SetSubscription("solo-2", renewed)
	if _, err := r.b.Notify(ctx, subNote("solo-2", playstore.SubRenewed)); err != nil {
		t.Fatalf("the renewal at Solo: %v", err)
	}
	wantBalance(t, "Solo again", balance(renew.Add(time.Second), runs), tenant.TierSolo, meter.SoloIncludedCredits, 0, 500)
}

// Invariant: a deferred downgrade keeps Plus, and the paid Plus period's start, when Play shows the pending Solo item with
// its own expiry, the end of the period after Plus's
// Category: money
// Attack: the item ending last read as the one entitled now, so Solo applies at once, or the period's end taken as Solo's
// and its start a month before it, after Plus's runs, so they come back
// Refused: nothing refused: the downgrade is applied as Plus until the period paid for ends
func TestAPlayDeferredDowngradeWhosePendingItemShowsItsExpiry(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	clock := now
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTiers(func(context.Context) bool { return true })
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
	var plus string
	for _, tr := range r.catalog.Tiers {
		if tr.ID == "plus" {
			plus = tr.GoogleProduct
		}
	}
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	balance := func(at time.Time, runs []used) meter.Balance { return balanceAt(t, r.tenants, r.ledger, id, at, runs) }

	end := now.AddDate(0, 1, 0)
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end))
	if out, err := r.b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("Solo: %+v %v", out, err)
	}
	runs := []used{{now.AddDate(0, 0, 2), 300}}
	clock = now.AddDate(0, 0, 3)
	r.play.SetProduct("bot.tafs.credits.500", "pack-1", playstoretest.Product(token, clock))
	if _, err := r.b.Purchased(ctx, "bot.tafs.credits.500", "pack-1", appstore.Caller{TenantID: id}); err != nil {
		t.Fatalf("a 500-credit pack: %v", err)
	}
	wantBalance(t, "Solo, 300 used, a pack", balance(now.AddDate(0, 0, 5), runs), tenant.TierSolo, meter.SoloIncludedCredits, 300, 500)

	// The upgrade, ten days in (CHARGE_FULL_PRICE): a new token linked to Solo's, a month from now.
	up := now.AddDate(0, 0, 10)
	clock = up
	upgrade := playstoretest.Subscription(plus, playstore.StateActive, token, up, up.AddDate(0, 1, 0))
	upgrade["linkedPurchaseToken"] = "solo-1"
	r.play.SetSubscription("plus-1", upgrade)
	if out, err := r.b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the upgrade: %+v %v", out, err)
	}
	wantBalance(t, "upgraded to Plus", balance(up.AddDate(0, 0, 1), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 0, 500)
	runs = append(runs, used{up.AddDate(0, 0, 2), 1000})
	wantBalance(t, "Plus, 1000 used", balance(up.AddDate(0, 0, 3), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	// The downgrade, five days into Plus, DEFERRED: a new token linked to Plus's, with Plus (renewal off, ending with the period
	// paid for, the change pending) and Solo (no expiry until it starts).
	renew := up.AddDate(0, 1, 0)
	clock = up.AddDate(0, 0, 5)
	items := func(pending bool, soloEnds time.Time) []any {
		old := map[string]any{"productId": plus, "expiryTime": renew.UTC().Format(time.RFC3339Nano), "autoRenewingPlan": map[string]any{"autoRenewEnabled": false}}
		if pending {
			old["deferredItemReplacement"] = map[string]any{"productId": r.solo}
		}
		next := map[string]any{"productId": r.solo, "autoRenewingPlan": map[string]any{"autoRenewEnabled": true}}
		if !soloEnds.IsZero() {
			next["expiryTime"] = soloEnds.UTC().Format(time.RFC3339Nano)
		}
		return []any{old, next}
	}
	deferred := playstoretest.Subscription(plus, playstore.StateActive, token, clock, renew)
	// Solo, pending, shows the expiry of the period after Plus's: the item ending last is the one not started yet.
	deferred["linkedPurchaseToken"], deferred["lineItems"] = "plus-1", items(true, renew.AddDate(0, 1, 0))
	r.play.SetSubscription("solo-2", deferred)
	if out, err := r.b.Purchased(ctx, r.solo, "solo-2", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the deferred downgrade: %+v %v", out, err)
	}
	r.play.SetSubscription("plus-1", playstoretest.Subscription(plus, playstore.StateExpired, token, up, clock))
	if _, err := r.b.Notify(ctx, subNote("plus-1", playstore.SubExpired)); err != nil {
		t.Fatalf("the replaced token's end: %v", err)
	}
	wantBalance(t, "a downgrade chosen", balance(up.AddDate(0, 0, 6), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)
	wantBalance(t, "Plus's last hour", balance(renew.Add(-time.Hour), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	clock = renew.Add(time.Minute)
	renewed := playstoretest.Subscription(plus, playstore.StateActive, token, renew, renew.AddDate(0, 1, 0))
	renewed["linkedPurchaseToken"], renewed["lineItems"], renewed["acknowledgementState"] = "plus-1", items(false, renew.AddDate(0, 1, 0)), playstore.AckDone
	r.play.SetSubscription("solo-2", renewed)
	if _, err := r.b.Notify(ctx, subNote("solo-2", playstore.SubRenewed)); err != nil {
		t.Fatalf("the renewal at Solo: %v", err)
	}
	wantBalance(t, "Solo again", balance(renew.Add(time.Hour), runs), tenant.TierSolo, meter.SoloIncludedCredits, 0, 500)
}

// Invariant: a renewed Play subscription's period is the month before its expiry, though its startTime stays the first
// purchase's: Play gives no period start
// Category: money
// Attack: the period taken from the startTime runs from the first purchase, so every earlier month's runs count against
// this one
// Refused: nothing refused: each renewal is a new period with its own credits
func TestARenewedPlaySubscriptionCountsOnlyItsOwnMonth(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	clock := now
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTiers(func(context.Context) bool { return true })
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	balance := func(at time.Time, runs []used) meter.Balance { return balanceAt(t, r.tenants, r.ledger, id, at, runs) }

	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now, now.AddDate(0, 1, 0)))
	if out, err := r.b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("Solo: %+v %v", out, err)
	}
	runs := []used{{now.AddDate(0, 0, 2), 300}}
	wantBalance(t, "the first month", balance(now.AddDate(0, 0, 3), runs), tenant.TierSolo, meter.SoloIncludedCredits, 300, 0)

	// Two renewals of the same token: its startTime stays the first purchase's.
	for m := 1; m <= 2; m++ {
		clock = now.AddDate(0, m, 0).Add(time.Minute)
		renewed := playstoretest.Subscription(r.solo, playstore.StateActive, token, now, now.AddDate(0, m+1, 0))
		renewed["acknowledgementState"] = playstore.AckDone
		r.play.SetSubscription("solo-1", renewed)
		if _, err := r.b.Notify(ctx, subNote("solo-1", playstore.SubRenewed)); err != nil {
			t.Fatalf("renewal %d: %v", m, err)
		}
		runs = append(runs, used{now.AddDate(0, m, 2), 100})
		wantBalance(t, fmt.Sprintf("month %d", m+1), balance(now.AddDate(0, m, 3), runs), tenant.TierSolo, meter.SoloIncludedCredits, 100, 0)
	}
}

// Invariant: after the renewal at Solo, Solo's period runs and Plus's credits end, even when Play's record still lists the
// replaced Plus item with its replacement, its expiry past
// Category: money
// Attack: the replaced item read as the one running after its end, so Plus's tier and its past period are kept
// Refused: nothing refused: the replaced item counts only while its period runs
func TestAPlayRenewalThatStillListsTheReplacedItem(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	clock := now
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTiers(func(context.Context) bool { return true })
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return clock })
	var plus string
	for _, tr := range r.catalog.Tiers {
		if tr.ID == "plus" {
			plus = tr.GoogleProduct
		}
	}
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	balance := func(at time.Time, runs []used) meter.Balance { return balanceAt(t, r.tenants, r.ledger, id, at, runs) }

	end := now.AddDate(0, 1, 0)
	r.play.SetSubscription("solo-1", playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end))
	if out, err := r.b.Purchased(ctx, r.solo, "solo-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("Solo: %+v %v", out, err)
	}
	runs := []used{{now.AddDate(0, 0, 2), 300}}
	clock = now.AddDate(0, 0, 3)
	r.play.SetProduct("bot.tafs.credits.500", "pack-1", playstoretest.Product(token, clock))
	if _, err := r.b.Purchased(ctx, "bot.tafs.credits.500", "pack-1", appstore.Caller{TenantID: id}); err != nil {
		t.Fatalf("a 500-credit pack: %v", err)
	}
	wantBalance(t, "Solo, 300 used, a pack", balance(now.AddDate(0, 0, 5), runs), tenant.TierSolo, meter.SoloIncludedCredits, 300, 500)

	// The upgrade, ten days in (CHARGE_FULL_PRICE): a new token linked to Solo's, a month from now.
	up := now.AddDate(0, 0, 10)
	clock = up
	upgrade := playstoretest.Subscription(plus, playstore.StateActive, token, up, up.AddDate(0, 1, 0))
	upgrade["linkedPurchaseToken"] = "solo-1"
	r.play.SetSubscription("plus-1", upgrade)
	if out, err := r.b.Purchased(ctx, plus, "plus-1", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the upgrade: %+v %v", out, err)
	}
	wantBalance(t, "upgraded to Plus", balance(up.AddDate(0, 0, 1), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 0, 500)
	runs = append(runs, used{up.AddDate(0, 0, 2), 1000})
	wantBalance(t, "Plus, 1000 used", balance(up.AddDate(0, 0, 3), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	// The downgrade, five days into Plus, DEFERRED: a new token linked to Plus's, with Plus (renewal off, ending with the period
	// paid for, the change pending) and Solo (no expiry until it starts).
	renew := up.AddDate(0, 1, 0)
	clock = up.AddDate(0, 0, 5)
	items := func(pending bool, soloEnds time.Time) []any {
		old := map[string]any{"productId": plus, "expiryTime": renew.UTC().Format(time.RFC3339Nano), "autoRenewingPlan": map[string]any{"autoRenewEnabled": false}}
		if pending {
			old["deferredItemReplacement"] = map[string]any{"productId": r.solo}
		}
		next := map[string]any{"productId": r.solo, "autoRenewingPlan": map[string]any{"autoRenewEnabled": true}}
		if !soloEnds.IsZero() {
			next["expiryTime"] = soloEnds.UTC().Format(time.RFC3339Nano)
		}
		return []any{old, next}
	}
	deferred := playstoretest.Subscription(plus, playstore.StateActive, token, clock, renew)
	// Solo, pending, shows the expiry of the period after Plus's: the item ending last is the one not started yet.
	deferred["linkedPurchaseToken"], deferred["lineItems"] = "plus-1", items(true, renew.AddDate(0, 1, 0))
	r.play.SetSubscription("solo-2", deferred)
	if out, err := r.b.Purchased(ctx, r.solo, "solo-2", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the deferred downgrade: %+v %v", out, err)
	}
	r.play.SetSubscription("plus-1", playstoretest.Subscription(plus, playstore.StateExpired, token, up, clock))
	if _, err := r.b.Notify(ctx, subNote("plus-1", playstore.SubExpired)); err != nil {
		t.Fatalf("the replaced token's end: %v", err)
	}
	wantBalance(t, "a downgrade chosen", balance(up.AddDate(0, 0, 6), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)
	wantBalance(t, "Plus's last hour", balance(renew.Add(-time.Hour), runs), tenant.TierPlus, meter.SoloPlusIncludedCredits, 1000, 500)

	clock = renew.Add(time.Minute)
	renewed := playstoretest.Subscription(plus, playstore.StateActive, token, renew, renew.AddDate(0, 1, 0))
	// The record after the renewal still lists Plus with its replacement, its expiry now past: Solo's period runs.
	renewed["linkedPurchaseToken"], renewed["lineItems"], renewed["acknowledgementState"] = "plus-1", items(true, renew.AddDate(0, 1, 0)), playstore.AckDone
	r.play.SetSubscription("solo-2", renewed)
	if _, err := r.b.Notify(ctx, subNote("solo-2", playstore.SubRenewed)); err != nil {
		t.Fatalf("the renewal at Solo: %v", err)
	}
	wantBalance(t, "Solo again", balance(renew.Add(time.Hour), runs), tenant.TierSolo, meter.SoloIncludedCredits, 0, 500)
}
