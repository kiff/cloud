package appstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/appstore/appstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// note is a notification of kind as Apple signs it, carrying tx and, unless nil, renewal as its signed renewal info,
// decoded by the verifier; renewalBy signs the renewal info, s when nil.
func note(t *testing.T, s *appstoretest.Signer, kind, uuid string, tx, renewal map[string]any, renewalBy *appstoretest.Signer) (appstore.Notification, *appstore.Transaction) {
	t.Helper()
	v := appstore.NewTestVerifier(s.Root, bundle, []string{"Production", "Sandbox"}, func() time.Time { return now })
	data := map[string]any{"bundleId": bundle, "environment": "Production", "signedTransactionInfo": s.Sign(t, tx)}
	if renewal != nil {
		if renewalBy == nil {
			renewalBy = s
		}
		data["signedRenewalInfo"] = renewalBy.Sign(t, renewal)
	}
	n, x, err := v.DecodeNotification(s.Sign(t, map[string]any{"notificationType": kind, "notificationUUID": uuid, "signedDate": now.UnixMilli(), "data": data}))
	if err != nil || x == nil {
		t.Fatalf("%s: %v", uuid, err)
	}
	return n, x
}

func renewalInfo(orig, product string, renews int) map[string]any {
	return map[string]any{"originalTransactionId": orig, "autoRenewProductId": product, "productId": "p", "autoRenewStatus": renews,
		"environment": "Production", "signedDate": now.UnixMilli()}
}

// Invariant: KIFF reads the product a subscription renews as only from Apple's signed renewal info about that same
// subscription, in the same environment
// Category: money
// Attack: renewal info signed by someone else, or another subscription's, marking a change of plan that wasn't made
// Refused: renewal info that doesn't verify or names another subscription is left unread; the notification still applies
func TestAppleRenewalInfoSaysWhatTheSubscriptionRenewsAs(t *testing.T) {
	s := appstoretest.New(t)
	tx := txn("r-1", "plus", "tok", now, now.AddDate(0, 1, 0))
	for name, c := range map[string]struct {
		renewal  map[string]any
		by       *appstoretest.Signer
		known    bool
		renewsAs string
	}{
		"a downgrade scheduled":           {renewal: renewalInfo("orig-1", "solo", 1), known: true, renewsAs: "solo"},
		"renewing as it is":               {renewal: renewalInfo("orig-1", "plus", 1), known: true},
		"renewal off":                     {renewal: renewalInfo("orig-1", "solo", 0), known: true},
		"no renewal info":                 {},
		"another subscription's":          {renewal: renewalInfo("orig-2", "solo", 1)},
		"signed under another root":       {renewal: renewalInfo("orig-1", "solo", 1), by: appstoretest.New(t)},
		"another environment's (Sandbox)": {renewal: func() map[string]any { m := renewalInfo("orig-1", "solo", 1); m["environment"] = "Sandbox"; return m }()},
	} {
		_, x := note(t, s, appstore.DidChangeRenewalPref, "n-"+name, tx, c.renewal, c.by)
		if x.RenewalKnown != c.known || x.RenewsAs != c.renewsAs || x.ProductID != "plus" {
			t.Errorf("%s: known %v renews as %q (product %q)", name, x.RenewalKnown, x.RenewsAs, x.ProductID)
		}
	}
}

// Invariant: the account keeps the change of tier Apple has scheduled for the renewal, from Apple's own record of the
// renewal: set by the notification that says so, kept through a transaction the app sends, cleared once undone or applied
// Category: money
// Attack: the app's own transaction, which carries no renewal info, clearing or setting the scheduled change
// Refused: nothing refused: the plan and its credits stay as the running period says
func TestAppleKeepsTheChangeItScheduledForTheRenewal(t *testing.T) {
	ctx := context.Background()
	r, on := switchedRig(t)
	*on = true
	solo, plus := r.catalog.Solo.AppleProduct, tierProduct(t, r, "plus")
	s := appstoretest.New(t)
	id, token := r.account(t, nil)
	ends := now.AddDate(0, 1, 0)
	plusTx := txn("s-1", plus, token, now, ends)
	if _, err := r.p.Purchased(ctx, decoded(t, plusTx), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	scheduled := func(step string) (tenant.SoloTier, time.Time, bool) {
		t.Helper()
		got, err := r.tenants.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return tenant.SoloTierNext(got, now)
	}
	apply := func(step, kind string, tx, renewal map[string]any) {
		t.Helper()
		n, x := note(t, s, kind, "n-"+step, tx, renewal, nil)
		if res, err := r.p.Notify(ctx, n, x); err != nil || res.Action != "solo" {
			t.Fatalf("%s: %+v %v", step, res, err)
		}
	}
	if _, _, ok := scheduled("bought"); ok {
		t.Fatal("scheduled at the purchase")
	}
	// Solo chosen in the period: Apple's DID_CHANGE_RENEWAL_PREF (DOWNGRADE) names it in the renewal info.
	apply("downgrade", appstore.DidChangeRenewalPref, plusTx, renewalInfo("orig-1", solo, 1))
	if tier, at, ok := scheduled("downgrade"); !ok || tier != tenant.TierSolo || !at.Equal(ends.Truncate(time.Second)) {
		t.Fatalf("the downgrade: %q %v %v", tier, at, ok)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.SoloTierOf(got) != tenant.TierPlus {
		t.Fatalf("the tier changed before the renewal: %q", tenant.SoloTierOf(got))
	}
	// The app sends Plus's transaction again (a restore, Transaction.updates): it carries no renewal info.
	if _, err := r.p.Purchased(ctx, decoded(t, plusTx), appstore.Caller{TenantID: id}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := scheduled("the app's transaction"); !ok {
		t.Fatal("the app's transaction cleared the scheduled change")
	}
	// Plus chosen again before the renewal: Apple's renewal info says Plus, and nothing is scheduled.
	apply("undone", appstore.DidChangeRenewalPref, plusTx, renewalInfo("orig-1", plus, 1))
	if _, _, ok := scheduled("undone"); ok {
		t.Fatal("still scheduled once undone")
	}
	// Solo again, then the renewal at Solo: applied, and nothing is scheduled.
	apply("again", appstore.DidChangeRenewalPref, plusTx, renewalInfo("orig-1", solo, 1))
	r.p.WithClock(func() time.Time { return ends.Add(time.Minute) })
	apply("renewed", appstore.DidRenew, txn("s-2", solo, token, ends, ends.AddDate(0, 1, 0)), renewalInfo("orig-1", solo, 1))
	got, _ = r.tenants.Get(ctx, id)
	if _, scheduledNow := got.Metadata[tenant.MetadataKeySoloTierNext]; scheduledNow || tenant.SoloTierOf(got) != tenant.TierSolo {
		t.Fatalf("after the renewal: %q %v", tenant.SoloTierOf(got), got.Metadata[tenant.MetadataKeySoloTierNext])
	}
	// A change scheduled, then the subscription's end: nothing is scheduled on an account with no plan.
	soloTx := txn("s-2", solo, token, ends, ends.AddDate(0, 1, 0))
	apply("scheduled before the end", appstore.DidChangeRenewalPref, soloTx, renewalInfo("orig-1", plus, 1))
	if _, _, ok := scheduled("scheduled before the end"); !ok {
		t.Fatal("not scheduled before the end")
	}
	r.p.WithClock(func() time.Time { return ends.AddDate(0, 1, 1) })
	n, x := note(t, s, appstore.Expired, "n-expired", soloTx, renewalInfo("orig-1", plus, 0), nil)
	if res, err := r.p.Notify(ctx, n, x); err != nil || res.Action != "ended" {
		t.Fatalf("the end: %+v %v", res, err)
	}
	got, _ = r.tenants.Get(ctx, id)
	if _, scheduledNow := got.Metadata[tenant.MetadataKeySoloTierNext]; scheduledNow {
		t.Fatalf("still scheduled after the end: %v", got.Metadata[tenant.MetadataKeySoloTierNext])
	}
}
