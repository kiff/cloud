package appstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// switchedRig is the rig with the solo_tiers switch read from *on.
func switchedRig(t *testing.T) (*rig, *bool) {
	r := newRig(t)
	on := new(bool)
	r.p.WithTiers(func(context.Context) bool { return *on })
	return r, on
}

func tierProduct(t *testing.T, r *rig, id string) string {
	t.Helper()
	for _, tr := range r.catalog.Tiers {
		if tr.ID == id {
			return tr.AppleProduct
		}
	}
	t.Fatalf("no tier %q in the catalog", id)
	return ""
}

// Invariant: Solo Plus and Solo Max give their credits only while the solo_tiers switch is on; off, a purchase of either records
// and grants nothing, and the account stays as it was.
// Category: money
// Attack: a tier bought (a sandbox or licence-test purchase, a product switched on in the store too early) before the owner's yes
func TestATierIsNotSoldWhileTheSwitchIsOff(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	plus := tierProduct(t, r, "plus")
	id, token := r.account(t, nil)
	res, err := r.p.Purchased(ctx, decoded(t, txn("p-1", plus, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id})
	if !errors.Is(err, appstore.ErrUnknownProduct) {
		t.Fatalf("a tier while the switch is off: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.PlanFor(got).Canonical == tenant.PlanSolo || got.Metadata[tenant.MetadataKeySoloTier] != nil || tenant.BillingSourceOf(got) != tenant.BillingNone {
		t.Fatalf("written while off: %v", got.Metadata)
	}
	// Without WithTiers at all, the same.
	bare := newRig(t)
	bid, btoken := bare.account(t, nil)
	if _, err := bare.p.Purchased(ctx, decoded(t, txn("p-2", plus, btoken, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: bid}); !errors.Is(err, appstore.ErrUnknownProduct) {
		t.Fatalf("no switch read: %v", err)
	}

	*on = true
	if res, err := r.p.Purchased(ctx, decoded(t, txn("p-3", plus, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("on: %+v %v", res, err)
	}
	got, _ = r.tenants.Get(ctx, id)
	if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.SoloTierOf(got) != tenant.TierPlus || tenant.BillingSourceOf(got) != tenant.BillingApple {
		t.Fatalf("on: %v", got.Metadata)
	}
	if _, to := tenant.Period(got, now.Add(time.Hour)); meter.SoloIncludedIn(got, to) != meter.SoloPlusIncludedCredits {
		t.Fatalf("plus includes %d", meter.SoloIncludedIn(got, to))
	}
}

// Invariant: turning the switch off stops new sales, never what an account already paid for: the subscription that bills it at a
// tier renews at that tier, and its end or refund still applies.
// Category: money
// Attack: the switch turned off after launch, and a Plus subscriber's renewal refused, so they pay and get nothing
func TestTurningTheSwitchOffKeepsATierAlreadyBilled(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	maxP := tierProduct(t, r, "max")
	id, token := r.account(t, nil)
	*on = true
	if _, err := r.p.Purchased(ctx, decoded(t, txn("m-1", maxP, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	*on = false
	start, end := now.AddDate(0, 1, 0), now.AddDate(0, 2, 0)
	tx := decoded(t, txn("m-2", maxP, token, start, end))
	if res, err := r.p.Notify(ctx, appstore.Notification{NotificationType: appstore.DidRenew, NotificationUUID: "n-renew"}, &tx); err != nil || res.Action != "solo" {
		t.Fatalf("a max renewal while off: %+v %v", res, err)
	}
	if got, _ := r.tenants.Get(ctx, id); tenant.SoloTierOf(got) != tenant.TierMax {
		t.Fatalf("tier %q", tenant.SoloTierOf(got))
	}
	// Another account's tier, while off: refused.
	other, otoken := r.account(t, nil)
	o := txn("m-3", maxP, otoken, now, now.AddDate(0, 1, 0))
	o["originalTransactionId"] = "orig-other"
	if _, err := r.p.Purchased(ctx, decoded(t, o), appstore.Caller{TenantID: other}); !errors.Is(err, appstore.ErrUnknownProduct) {
		t.Fatalf("another account's max while off: %v", err)
	}
	// The refund still ends it.
	refund := txn("m-2", maxP, token, start, end)
	refund["revocationDate"] = start.Add(time.Hour).UnixMilli()
	rtx := decoded(t, refund)
	if res, err := r.p.Notify(ctx, appstore.Notification{NotificationType: appstore.Refund, NotificationUUID: "n-refund"}, &rtx); err != nil || res.Action != "ended" {
		t.Fatalf("refund while off: %+v %v", res, err)
	}
}

// Invariant: a change of tier gives the new tier's credits for the period the store bills from the change, and a period that ended
// before it keeps the tier it was billed at; a late event for the subscription before the change never takes the tier back.
// Category: money
// Attack: an upgrade replayed, or the old product's late notification, dropping the account back mid-period; a period settled after
// a downgrade at the lower tier's credits
func TestAChangeOfTierKeepsEachPeriodAtItsOwnTier(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	*on = true
	solo, plus := r.catalog.Solo.AppleProduct, tierProduct(t, r, "plus")
	id, token := r.account(t, nil)
	if _, err := r.p.Purchased(ctx, decoded(t, txn("s-1", solo, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	// Apple's upgrade in Solo's group: same original transaction, a new period from now.
	up := now.AddDate(0, 0, 10)
	r.p.WithClock(func() time.Time { return up })
	if res, err := r.p.Purchased(ctx, decoded(t, txn("s-2", plus, token, up, up.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("upgrade: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if h := tenant.SoloTierHistory(got); tenant.SoloTierOf(got) != tenant.TierPlus || len(h) != 1 || h[0].Tier != tenant.TierSolo || !h[0].Until.Equal(up) {
		t.Fatalf("upgrade: %v", got.Metadata)
	}
	if meter.SoloIncludedIn(got, up) != meter.SoloIncludedCredits || meter.SoloIncludedIn(got, up.AddDate(0, 1, 0)) != meter.SoloPlusIncludedCredits {
		t.Fatalf("the period before the upgrade at %d, after at %d", meter.SoloIncludedIn(got, up), meter.SoloIncludedIn(got, up.AddDate(0, 1, 0)))
	}
	// Solo's last renewal, arriving late: older than the upgrade, ignored.
	late := decoded(t, txn("s-1", solo, token, now, now.AddDate(0, 1, 0)))
	if res, err := r.p.Notify(ctx, appstore.Notification{NotificationType: appstore.DidRenew, NotificationUUID: "n-late"}, &late); err != nil || !res.Ignored {
		t.Fatalf("a late solo renewal: %+v %v", res, err)
	}
	if got, _ = r.tenants.Get(ctx, id); tenant.SoloTierOf(got) != tenant.TierPlus {
		t.Fatalf("taken back to %q", tenant.SoloTierOf(got))
	}
	// A downgrade at the renewal: Plus's period keeps Plus, the next is Solo.
	renew := up.AddDate(0, 1, 0)
	r.p.WithClock(func() time.Time { return renew })
	if _, err := r.p.Purchased(ctx, decoded(t, txn("s-3", solo, token, renew, renew.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	got, _ = r.tenants.Get(ctx, id)
	if meter.SoloIncludedIn(got, renew) != meter.SoloPlusIncludedCredits || meter.SoloIncludedIn(got, renew.AddDate(0, 1, 0)) != meter.SoloIncludedCredits {
		t.Fatalf("after the downgrade: before %d, after %d", meter.SoloIncludedIn(got, renew), meter.SoloIncludedIn(got, renew.AddDate(0, 1, 0)))
	}
	if r.meta(t, id, billing.MetaBillingStatus) != billing.StatusActive {
		t.Fatal("not active")
	}
}

// Invariant: a store test purchase of Plus or Max on an account that takes only real ones is the same bounded test grant as Solo's:
// Solo's credits, for at most a week; never a tier's.
// Category: money
// Attack: a TestFlight or licence tester buying Max in the sandbox for 12,000 free credits
func TestATestPurchaseOfATierIsSolosTestGrant(t *testing.T) {
	ctx := context.Background()
	r, grants, _ := testRig(t)
	on := true
	r.p.WithTiers(func(context.Context) bool { return on })
	maxP := tierProduct(t, r, "max")
	fresh, token := r.account(t, nil)
	m := txn("t-1", maxP, token, now, now.Add(5*time.Minute))
	m["originalTransactionId"], m["environment"] = "orig-test-max", appstore.EnvSandbox
	res, err := r.p.Purchased(ctx, decoded(t, m), appstore.Caller{TenantID: fresh})
	if err != nil || res.Action != "solo_test" {
		t.Fatalf("a sandbox max: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, fresh)
	if tenant.SoloTierOf(got) != tenant.TierSolo {
		t.Fatalf("a test max gave the %q tier", tenant.SoloTierOf(got))
	}
	if _, to := tenant.Period(got, now.Add(time.Minute)); meter.SoloIncludedIn(got, to) != meter.SoloIncludedCredits {
		t.Fatal("a test max gave more than Solo's credits")
	}
	if g, ok, _ := grants.Of(ctx, fresh); !ok || g.Until.After(now.AddDate(0, 0, appstore.TestGrantDays)) {
		t.Fatalf("grant %+v", g)
	}
	// While the switch is off, a sandbox tier is refused outright.
	on = false
	other, otoken := r.account(t, nil)
	o := txn("t-2", maxP, otoken, now, now.Add(5*time.Minute))
	o["originalTransactionId"], o["environment"] = "orig-test-max-2", appstore.EnvSandbox
	if _, err := r.p.Purchased(ctx, decoded(t, o), appstore.Caller{TenantID: other}); err == nil {
		t.Fatal("a sandbox max granted while the tiers are off")
	}
}

// Invariant: while the switch is off, the renewal a tier keeps is of that very tier: the same App Store subscription (one
// original transaction across Solo's group) moving to another tier is refused, and the account keeps the tier it had.
// Category: money
// Attack: a Plus subscriber upgrading to Max in the App Store while the tiers aren't sold, riding on "the subscription already
// bills this account"
func TestWhileOffATierChangeOnTheSameSubscriptionIsRefused(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	plus, maxP := tierProduct(t, r, "plus"), tierProduct(t, r, "max")
	id, token := r.account(t, nil)
	*on = true
	if _, err := r.p.Purchased(ctx, decoded(t, txn("x-1", plus, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	*on = false
	up := now.AddDate(0, 0, 5)
	if _, err := r.p.Purchased(ctx, decoded(t, txn("x-2", maxP, token, up, up.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrUnknownProduct) {
		t.Fatalf("plus to max on the same subscription while off: %v", err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.SoloTierOf(got) != tenant.TierPlus || len(tenant.SoloTierHistory(got)) != 0 {
		t.Fatalf("tier %q, history %v", tenant.SoloTierOf(got), got.Metadata[tenant.MetadataKeySoloTierHistory])
	}
}

// Invariant: a test grant is Solo's credits whatever tier the account carried before: it writes the tier as Solo.
// Category: money
// Attack: an account left with an old "plus" (a reset, an ended subscription) getting a test grant and keeping 3,000 credits
func TestATestGrantOnAnAccountWithAnOldTierIsSolo(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeySoloTier: "plus"})
	res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "o-1", "orig-old-plus", token, now.Add(5*time.Minute)), appstore.Caller{TenantID: id})
	if err != nil || res.Action != "solo_test" {
		t.Fatalf("test grant: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.SoloTierOf(got) != tenant.TierSolo {
		t.Fatalf("tier %q on a test grant", tenant.SoloTierOf(got))
	}
	if _, to := tenant.Period(got, now.Add(time.Minute)); meter.SoloIncludedIn(got, to) != meter.SoloIncludedCredits {
		t.Fatalf("a test grant includes %d", meter.SoloIncludedIn(got, to))
	}
}

// Invariant: two changes of tier before a period is settled keep each period at its own tier: Solo's period at 500 though the
// account moved to Plus, then Max, the same day.
// Category: money
// Attack: Solo → Plus → Max in one day, so Solo's unsettled period settles against Plus's 3,000 credits
func TestTwoChangesInOneDayKeepEachPeriodAtItsTier(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	*on = true
	solo, plus, maxP := r.catalog.Solo.AppleProduct, tierProduct(t, r, "plus"), tierProduct(t, r, "max")
	id, token := r.account(t, nil)
	if _, err := r.p.Purchased(ctx, decoded(t, txn("d-1", solo, token, now, now.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	up1, up2 := now.AddDate(0, 0, 10), now.AddDate(0, 0, 10).Add(3*time.Hour)
	for _, c := range []struct {
		id, product string
		at          time.Time
	}{{"d-2", plus, up1}, {"d-3", maxP, up2}} {
		r.p.WithClock(func() time.Time { return c.at })
		if _, err := r.p.Purchased(ctx, decoded(t, txn(c.id, c.product, token, c.at, c.at.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := r.tenants.Get(ctx, id)
	for _, c := range []struct {
		to   time.Time
		want int64
	}{{up1, meter.SoloIncludedCredits}, {up2, meter.SoloPlusIncludedCredits}, {up2.AddDate(0, 1, 0), meter.SoloMaxIncludedCredits}} {
		if got := meter.SoloIncludedIn(got, c.to); got != c.want {
			t.Fatalf("the period to %v includes %d, want %d", c.to, got, c.want)
		}
	}
}

// Invariant: a Solo period the app sends that hasn't started yet changes nothing: Apple's downgrade in Solo's group starts at the
// renewal, so the plan, its tier and its dates stay as the running period says until the renewal's own transaction comes.
// Category: money
// Attack: a downgrade bought in the app, its transaction sent at once, dropping Plus to Solo's credits mid-period, or the app
// told "Until then, you keep Plus" while KIFF already applied Solo
func TestAPeriodTheAppSendsBeforeItStartsChangesNothing(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	*on = true
	solo, plus := r.catalog.Solo.AppleProduct, tierProduct(t, r, "plus")
	id, token := r.account(t, nil)
	ends := now.AddDate(0, 1, 0)
	if _, err := r.p.Purchased(ctx, decoded(t, txn("g-1", plus, token, now, ends)), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	before, _ := r.tenants.Get(ctx, id)
	// The downgrade, bought ten days in: its period starts at Plus's renewal.
	r.p.WithClock(func() time.Time { return now.AddDate(0, 0, 10) })
	res, err := r.p.Purchased(ctx, decoded(t, txn("g-2", solo, token, ends, ends.AddDate(0, 1, 0))), appstore.Caller{TenantID: id})
	if err != nil || !res.Ignored {
		t.Fatalf("a downgrade sent before it starts: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.SoloTierOf(got) != tenant.TierPlus || len(tenant.SoloTierHistory(got)) != 0 ||
		got.Metadata[tenant.MetadataKeyPeriodEnd] != before.Metadata[tenant.MetadataKeyPeriodEnd] {
		t.Fatalf("changed before it starts: %v", got.Metadata)
	}
	if _, to := tenant.Period(got, now.AddDate(0, 0, 10)); meter.SoloIncludedIn(got, to) != meter.SoloPlusIncludedCredits {
		t.Fatalf("the running period includes %d", meter.SoloIncludedIn(got, to))
	}
	// A few seconds ahead of KIFF's clock is a period that has started.
	r.p.WithClock(func() time.Time { return ends.Add(-time.Minute) })
	if res, err := r.p.Purchased(ctx, decoded(t, txn("g-2", solo, token, ends, ends.AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("at the renewal: %+v %v", res, err)
	}
	got, _ = r.tenants.Get(ctx, id)
	if tenant.SoloTierOf(got) != tenant.TierSolo || meter.SoloIncludedIn(got, ends) != meter.SoloPlusIncludedCredits {
		t.Fatalf("at the renewal: tier %q, Plus's period includes %d", tenant.SoloTierOf(got), meter.SoloIncludedIn(got, ends))
	}
	// Apple's own word on a renewal is applied as it comes, whatever its date.
	other, otoken := r.account(t, nil)
	o := txn("g-3", plus, otoken, now, ends)
	o["originalTransactionId"] = "orig-g-other"
	if _, err := r.p.Purchased(ctx, decoded(t, o), appstore.Caller{TenantID: other}); err != nil {
		t.Fatal(err)
	}
	r.p.WithClock(func() time.Time { return now })
	n := txn("g-4", plus, otoken, ends, ends.AddDate(0, 1, 0))
	n["originalTransactionId"] = "orig-g-other"
	tx := decoded(t, n)
	if res, err := r.p.Notify(ctx, appstore.Notification{NotificationType: appstore.DidRenew, NotificationUUID: "n-g-renew"}, &tx); err != nil || res.Action != "solo" {
		t.Fatalf("Apple's renewal: %+v %v", res, err)
	}
}
