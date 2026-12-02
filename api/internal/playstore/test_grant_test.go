package playstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoralerts"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// grantRig is the Play rig with test grants on (grants shared with an App Store processor, as in production), the
// credits ledger read for packs bought.
func grantRig(t *testing.T) (*rig, *appstore.Processor, *appstore.MemoryTestGrants) {
	t.Helper()
	r := newRig(t)
	grants := &appstore.MemoryTestGrants{}
	p := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTestGrants(grants, operatoralerts.NewMemoryStore())
	r.b = playstore.NewBilling(r.play.Client(t), p, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return now })
	apple := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTestGrants(grants, nil)
	return r, apple, grants
}

// testSub puts a licence tester's Solo on Play under token, bound to the account's token.
func (r *rig) testSub(t *testing.T, purchase, accountToken string, expires time.Time) {
	t.Helper()
	s := playstoretest.Subscription(r.solo, playstore.StateActive, accountToken, now, expires)
	s["testPurchase"] = map[string]any{}
	r.play.SetSubscription(purchase, s)
}

func (r *rig) metaOf(t *testing.T, id, key string) any {
	t.Helper()
	return r.get(t, id).Metadata[key]
}

// Invariant: a Play licence tester's own fresh account sees the Solo it bought as a test purchase, bounded, and nobody else gets anything free
// Category: money
// Attack: customer zero is a licence tester on a fresh account; KIFF refused its Solo as a test purchase on an unlisted account
// (403 test_purchase). Opening test purchases wide would hand any licence tester, on any number of accounts, a free plan
// Refused: a test Solo on an account that never paid is a test Solo, once per account and per subscription, for 24 h to 7 days,
// at most 10 a day across both stores; a test pack, a second subscription, an account with money on it, and the switch off are
// refused as before
func TestALicenceTestersSoloOnAFreshAccountIsABoundedTestSolo(t *testing.T) {
	ctx := context.Background()
	r, apple, grants := grantRig(t)
	fresh, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	// A licence tester's "month" is minutes: the grant runs at least a day, from KIFF's clock.
	r.testSub(t, "tst-1", token, now.Add(5*time.Minute))
	out, err := r.b.Purchased(ctx, r.solo, "tst-1", appstore.Caller{TenantID: fresh})
	if err != nil || out.Action != "solo_test" || !out.Acknowledged {
		t.Fatalf("the tester's Solo: %+v %v", out, err)
	}
	got := r.get(t, fresh)
	until, ok := tenant.StoreTestUntil(got)
	if !ok || !until.Equal(now.Add(appstore.TestGrantMinHours*time.Hour)) {
		t.Fatalf("the grant's end: %v %v", until, ok)
	}
	// Read inside the grant (the rig's clock is fixed; the plan's reads use the time now).
	if err := r.tenants.SetMetadata(ctx, fresh, tenant.MetadataKeyStoreTestUntil, time.Now().Add(time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	got = r.get(t, fresh)
	if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.BillingSourceOf(got) != tenant.BillingGoogle ||
		got.Metadata[playstore.MetaPurchaseToken] != "tst-1" || got.Metadata[playstore.MetaExpiresAt] != until.Format(time.RFC3339) ||
		got.Metadata[appstore.MetaOriginalTransaction] != nil {
		t.Fatalf("the plan: %s %s %v", tenant.PlanFor(got).Canonical, tenant.BillingSourceOf(got), got.Metadata)
	}
	// Recorded as a test purchase (the launch numbers' paid_test).
	if p, ok, _ := r.purchases.Get(ctx, "tst-1"); !ok || !p.Test || p.TenantID != fresh {
		t.Fatalf("recorded: %+v %v", p, ok)
	}
	// Its renewal (the same token, Play's notification) changes nothing; another subscription on the account gets nothing more.
	r.testSub(t, "tst-1", token, now.Add(10*time.Minute))
	if out, err := r.b.Notify(ctx, subNote("tst-1", playstore.SubRenewed)); err != nil || !out.Duplicate {
		t.Fatalf("its renewal: %+v %v", out, err)
	}
	r.testSub(t, "tst-2", token, now.Add(time.Hour))
	if _, err := r.b.Purchased(ctx, r.solo, "tst-2", appstore.Caller{TenantID: fresh}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a second subscription on the account: %v", err)
	}
	if got := r.metaOf(t, fresh, playstore.MetaPurchaseToken); got != "tst-1" {
		t.Fatalf("the grant moved: %v", got)
	}
	// A test pack credits nothing.
	pack := playstoretest.Product(token, now)
	pack["purchaseType"] = 0
	r.play.SetProduct("bot.tafs.pack.pico", "tst-pack", pack)
	if _, err := r.b.Purchased(ctx, "bot.tafs.pack.pico", "tst-pack", appstore.Caller{TenantID: fresh}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a test pack: %v", err)
	}
	// The subscription can't be granted again on another account; another account's purchase is never this one's.
	other, otherToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, err := r.b.Purchased(ctx, r.solo, "tst-1", appstore.Caller{TenantID: other}); !errors.Is(err, appstore.ErrNotYours) {
		t.Fatalf("another account's test Solo: %v", err)
	}
	r.testSub(t, "tst-1", otherToken, now.Add(time.Hour))
	if _, err := r.b.Purchased(ctx, r.solo, "tst-1", appstore.Caller{TenantID: other}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("the same subscription on another account: %v", err)
	}
	// One grant per account across both stores: an account with an App Store grant gets none from Play.
	appleGranted, appleToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, err := apple.PurchasedAs(ctx, "", appstore.Transaction{TransactionID: "a-1", OriginalTransactionID: "orig-a", ProductID: r.catalog.Solo.AppleProduct,
		Type: appstore.TypeSubscription, PurchaseDate: now.UnixMilli(), ExpiresDate: now.Add(time.Hour).UnixMilli(), AppAccountToken: appleToken,
		Environment: appstore.EnvSandbox, Quantity: 1}, appstore.Caller{TenantID: appleGranted}); err != nil {
		t.Fatalf("the App Store grant: %v", err)
	}
	r.testSub(t, "tst-3", appleToken, now.Add(time.Hour))
	if _, err := r.b.Purchased(ctx, r.solo, "tst-3", appstore.Caller{TenantID: appleGranted}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a Play grant after an App Store one: %v", err)
	}
	// An account with money on it never takes one.
	paid, paidToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe"})
	r.testSub(t, "tst-4", paidToken, now.Add(time.Hour))
	if _, err := r.b.Purchased(ctx, r.solo, "tst-4", appstore.Caller{TenantID: paid}); !errors.Is(err, appstore.ErrSandbox) && !errors.Is(err, appstore.ErrBilledElsewhere) {
		t.Fatalf("a paid account's test Solo: %v", err)
	}
	if g, ok, _ := grants.Of(ctx, fresh); !ok || g.OriginalTransaction != "tst-1" {
		t.Fatalf("the grant kept: %+v %v", g, ok)
	}
	for _, id := range []string{other, paid} {
		if _, ok, _ := grants.Of(ctx, id); ok {
			t.Errorf("%s: granted", id)
		}
	}
	for _, tok := range []string{"tst-2", "tst-3", "tst-4"} {
		if r.play.Acks(tok) != 0 {
			t.Errorf("%s: acknowledged", tok)
		}
	}
}

// Off (no test grants on Play's processor), a licence tester's Solo on a fresh account is refused, as before.
func TestALicenceTestersSoloWithGrantsOffIsRefused(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	r.testSub(t, "tst-off", token, now.Add(time.Hour))
	if _, err := r.b.Purchased(ctx, r.solo, "tst-off", appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("grants off: %v", err)
	}
	if got := r.get(t, id); tenant.PlanFor(got).Canonical != tenant.PlanTrial || got.Metadata[tenant.MetadataKeyStoreTestUntil] != nil {
		t.Fatalf("grants off: %v", got.Metadata)
	}
}

// Real money on Play after a Play test grant applies, as on an account that never had one, inside the grant and after it;
// a real App Store Solo after a Play grant applies too.
func TestRealMoneyAfterAPlayTestGrantAppliesAndEndsIt(t *testing.T) {
	ctx := context.Background()
	granted := func(r *rig) (string, string) {
		t.Helper()
		id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
		r.testSub(t, "tst-"+id, token, now.Add(time.Hour))
		if _, err := r.b.Purchased(ctx, r.solo, "tst-"+id, appstore.Caller{TenantID: id}); err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	realSolo := func(t *testing.T, r *rig, id, token, purchase string) {
		t.Helper()
		end := now.AddDate(0, 1, 0)
		r.play.SetSubscription(purchase, playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end))
		if out, err := r.b.Purchased(ctx, r.solo, purchase, appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
			t.Fatalf("a real Solo: %+v %v", out, err)
		}
		got := r.get(t, id)
		if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.BillingSourceOf(got) != tenant.BillingGoogle ||
			got.Metadata[tenant.MetadataKeyStoreTestUntil] != "" || got.Metadata[playstore.MetaPurchaseToken] != purchase ||
			got.Metadata[playstore.MetaExpiresAt] != end.Format(time.RFC3339) {
			t.Fatalf("after the real Solo: %s %s %v", tenant.PlanFor(got).Canonical, tenant.BillingSourceOf(got), got.Metadata)
		}
	}
	for name, at := range map[string]time.Duration{"inside the grant": time.Hour, "after it ended": -time.Hour} {
		t.Run(name, func(t *testing.T) {
			r, _, _ := grantRig(t)
			id, token := granted(r)
			if err := r.tenants.SetMetadata(ctx, id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(at).Format(time.RFC3339)); err != nil {
				t.Fatal(err)
			}
			realSolo(t, r, id, token, "real-"+id)
		})
	}
	t.Run("a real pack", func(t *testing.T) {
		r, _, _ := grantRig(t)
		id, token := granted(r)
		r.play.SetProduct("bot.tafs.pack.pico", "real-pack", playstoretest.Product(token, now))
		if out, err := r.b.Purchased(ctx, "bot.tafs.pack.pico", "real-pack", appstore.Caller{TenantID: id}); err != nil || out.Action != "pack" {
			t.Fatalf("a real pack: %+v %v", out, err)
		}
		// The grant is gone, whole: its marker, its subscription and expiry, its source and its plan.
		got := r.get(t, id)
		for _, k := range []string{tenant.MetadataKeyStoreTestUntil, playstore.MetaPurchaseToken, playstore.MetaExpiresAt, tenant.MetadataKeyBillingSource} {
			if v := got.Metadata[k]; v != "" {
				t.Errorf("%s: %v", k, v)
			}
		}
		if got.Metadata[tenant.MetadataKeyPlan] != string(tenant.PlanTrial) {
			t.Errorf("plan: %v", got.Metadata[tenant.MetadataKeyPlan])
		}
		// A later test Solo on it gets nothing: it has money on it now, and it had its grant.
		r.testSub(t, "tst-again", token, now.Add(time.Hour))
		if _, err := r.b.Purchased(ctx, r.solo, "tst-again", appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrSandbox) {
			t.Fatalf("a test Solo after real money: %v", err)
		}
	})
	t.Run("an App Store grant, then a real Play Solo", func(t *testing.T) {
		r, apple, _ := grantRig(t)
		id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
		if _, err := apple.PurchasedAs(ctx, "", appstore.Transaction{TransactionID: "a-1", OriginalTransactionID: "orig-sb", ProductID: r.catalog.Solo.AppleProduct,
			Type: appstore.TypeSubscription, PurchaseDate: now.UnixMilli(), ExpiresDate: now.Add(time.Hour).UnixMilli(), AppAccountToken: token,
			Environment: appstore.EnvSandbox, Quantity: 1}, appstore.Caller{TenantID: id}); err != nil {
			t.Fatalf("the App Store grant: %v", err)
		}
		realSolo(t, r, id, token, "real-"+id)
		// The App Store grant's subscription and expiry are gone with it.
		if got := r.get(t, id); got.Metadata[appstore.MetaOriginalTransaction] != "" || got.Metadata[appstore.MetaExpiresAt] != "" {
			t.Fatalf("the App Store grant's keys: %v", got.Metadata)
		}
	})
	t.Run("an ended grant reads as no plan", func(t *testing.T) {
		r, _, _ := grantRig(t)
		id, _ := granted(r)
		if err := r.tenants.SetMetadata(ctx, id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(-time.Hour).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
		if got := r.get(t, id); tenant.PlanFor(got).Canonical != tenant.PlanTrial || tenant.BillingSourceOf(got) != tenant.BillingNone {
			t.Fatalf("ended: %s %s", tenant.PlanFor(got).Canonical, tenant.BillingSourceOf(got))
		}
	})
	t.Run("a real App Store Solo", func(t *testing.T) {
		r, apple, _ := grantRig(t)
		id, token := granted(r)
		res, err := apple.PurchasedAs(ctx, "", appstore.Transaction{TransactionID: "p-1", OriginalTransactionID: "orig-real", ProductID: r.catalog.Solo.AppleProduct,
			Type: appstore.TypeSubscription, PurchaseDate: now.UnixMilli(), ExpiresDate: time.Now().AddDate(0, 1, 0).UnixMilli(), AppAccountToken: token,
			Environment: "Production", Quantity: 1}, appstore.Caller{TenantID: id})
		if err != nil || res.Action != "solo" {
			t.Fatalf("a real App Store Solo: %+v %v", res, err)
		}
		got := r.get(t, id)
		if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.BillingSourceOf(got) != tenant.BillingApple ||
			got.Metadata[tenant.MetadataKeyStoreTestUntil] != "" || got.Metadata[appstore.MetaOriginalTransaction] != "orig-real" {
			t.Fatalf("after the App Store Solo: %s %s %v", tenant.PlanFor(got).Canonical, tenant.BillingSourceOf(got), got.Metadata)
		}
	})
}
