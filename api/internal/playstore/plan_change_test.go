package playstore_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// used is credits a taf's runs used at a time.
type used struct {
	at      time.Time
	credits int64
}

// balanceAt is the account's balance at at as /v1/credits/balance reads it: its kind, the period then, that period's tier, the
// credits the runs used in it and the packs' credits.
func balanceAt(t *testing.T, tenants tenant.Store, ledger packs.CreditLedger, id string, at time.Time, runs []used) meter.Balance {
	t.Helper()
	ctx := context.Background()
	got, err := tenants.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	kind, seats := meter.KindOf(got)
	from, to := tenant.Period(got, at)
	in := meter.BalanceIn{Kind: kind, Seats: seats, Tier: tenant.SoloTierIn(got, to)}
	for _, u := range runs {
		if !u.at.Before(from) && u.at.Before(to) && !u.at.After(at) {
			in.Used += u.credits
		}
	}
	if in.PacksDrawn, in.PacksLeft, err = ledger.Credits(ctx, id, from, to); err != nil {
		t.Fatal(err)
	}
	return meter.ComputeBalance(in)
}

// wantBalance checks b's tier, included and used credits, packs and what's left.
func wantBalance(t *testing.T, name string, b meter.Balance, tier tenant.SoloTier, included, usedCredits, packsLeft int64) {
	t.Helper()
	if b.Kind != meter.BalanceSolo || b.Tier != tier || b.Included != included || b.Used != usedCredits || b.PacksLeft != packsLeft ||
		b.Left == nil || *b.Left != included+packsLeft-usedCredits {
		left := "nil"
		if b.Left != nil {
			left = fmt.Sprint(*b.Left)
		}
		t.Fatalf("%s: %s %q included %d used %d packs %d left %s; want %q included %d used %d packs %d left %d", name, b.Kind, b.Tier,
			b.Included, b.Used, b.PacksLeft, left, tier, included, usedCredits, packsLeft, included+packsLeft-usedCredits)
	}
}

// Invariant: a Play Solo account's credits through a plan change: Solo with credits used and a pack bought, an upgrade to Plus
// on a linked token, and a deferred downgrade back to Solo; each period has its own tier's credits and counts only its own runs,
// and the pack's credits stay through both changes
// Category: money
// Attack: an upgrade that kept the old period would count Solo's runs against Plus; a deferred downgrade applied when the app
// sends it would take Plus's credits from a period paid for at Plus; a change that touched the packs would lose credits paid for
// Refused: nothing refused: the downgrade is applied as Plus until the period paid for ends
func TestAPlanChangeHistoryOnPlay(t *testing.T) {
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
