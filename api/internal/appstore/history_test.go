package appstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A purchase history is one account taken through the store's steps in order, its plan read after each as the app is
// shown it: meter.KindOf, which /v1/offering's `current` follows. A test that starts from one prepared state and makes one
// purchase can't see a step that leaves something behind for a later one.

// step reads the account after one step of its history: whether the app is shown Solo, and the keys a later step reads.
type step struct {
	name   string
	solo   bool   // the app is shown Solo
	marker bool   // a test grant's marker is on the account
	sub    string // the store subscription last recorded on the account ("" for none); an end keeps it
}

func (r *rig) shown(t *testing.T, id string, s step) {
	t.Helper()
	got, err := r.tenants.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	kind, _ := meter.KindOf(got)
	if (kind == meter.BalanceSolo) != s.solo {
		t.Fatalf("%s: shown %v (plan %v, marker %v), want Solo %v", s.name, kind, got.Metadata[tenant.MetadataKeyPlan],
			got.Metadata[tenant.MetadataKeyStoreTestUntil], s.solo)
	}
	if marker := got.Metadata[tenant.MetadataKeyStoreTestUntil]; (marker != nil && marker != "") != s.marker {
		t.Fatalf("%s: test grant marker %v, want one %v", s.name, marker, s.marker)
	}
	if sub := got.Metadata[appstore.MetaOriginalTransaction]; sub != s.sub && !(s.sub == "" && sub == nil) {
		t.Fatalf("%s: subscription %v, want %q", s.name, sub, s.sub)
	}
	if s.solo && tenant.BillingSourceOf(got) != tenant.BillingApple {
		t.Fatalf("%s: billed by %q, want Apple", s.name, tenant.BillingSourceOf(got))
	}
}

// lapse ends an Apple subscription as Apple does: its EXPIRED notification, carrying its last transaction (the period
// recorded, so not older than what the account holds).
func (r *rig) lapse(t *testing.T, uuid string, m map[string]any) {
	t.Helper()
	tx := decoded(t, m)
	res, err := r.p.Notify(context.Background(), appstore.Notification{NotificationType: appstore.Expired, NotificationUUID: uuid}, &tx)
	if err != nil || res.Action != "ended" {
		t.Fatalf("EXPIRED for %s: %+v %v", tx.OriginalTransactionID, res, err)
	}
}

// runningGrant puts the test grant's end ahead of the real clock, which meter.KindOf reads (the processor's clock here is fixed).
func (r *rig) runningGrant(t *testing.T, id string) {
	t.Helper()
	if err := r.tenants.SetMetadata(context.Background(), id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
}

// pastGrant puts the test grant's end behind us, as a day or a week going by would.
func (r *rig) pastGrant(t *testing.T, id string) {
	t.Helper()
	if err := r.tenants.SetMetadata(context.Background(), id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(-48*time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
}

// Invariant: an App Store tester's account, taken through a test grant, its end, being listed, a sandbox Solo, that Solo's
// expiry and a fresh Solo, is shown Solo exactly when it holds one
// Category: money
// Attack: a test grant's marker left behind by one step made a later Solo read as the trial: the purchase was applied and the
// app showed no plan. Each step was tested alone, from a state set up for it, so none saw it
// Refused: nothing refused: each purchase applies, each expiry ends the plan, and the app is shown what the account holds
func TestAnAppStoreTestersHistoryIsShownAsItHolds(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	r.shown(t, id, step{name: "a fresh account"})

	if res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-1", "orig-grant", token, now.Add(5*time.Minute)), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo_test" {
		t.Fatalf("the test grant: %+v %v", res, err)
	}
	r.runningGrant(t, id)
	r.shown(t, id, step{name: "the test grant", solo: true, marker: true, sub: "orig-grant"})

	r.pastGrant(t, id)
	r.shown(t, id, step{name: "the grant ended", marker: true, sub: "orig-grant"})

	r.p.WithSandboxAccounts(id)
	listedUntil := time.Now().Add(5 * time.Minute)
	listed := sandboxSolo(t, r, "s-2", "orig-listed", token, listedUntil)
	if res, err := r.p.Purchased(ctx, listed, appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("the listed account's Solo: %+v %v", res, err)
	}
	r.shown(t, id, step{name: "listed, a sandbox Solo", solo: true, sub: "orig-listed"})

	last := txn("s-3", r.catalog.Solo.AppleProduct, token, now, listedUntil)
	last["originalTransactionId"], last["environment"] = "orig-listed", appstore.EnvSandbox
	r.lapse(t, "e-1", last)
	r.shown(t, id, step{name: "that Solo expired", sub: "orig-listed"})

	fresh := sandboxSolo(t, r, "s-4", "orig-fresh", token, time.Now().Add(5*time.Minute))
	if res, err := r.p.Purchased(ctx, fresh, appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("a fresh Solo: %+v %v", res, err)
	}
	r.shown(t, id, step{name: "a fresh Solo", solo: true, sub: "orig-fresh"})
}

// Invariant: an account that had an App Store test grant, then pays, is shown Solo while it pays, after an expiry too
// Category: money
// Attack: the grant's marker, left behind by real money, would make a paid Solo read as the trial: the person pays and is shown
// no plan
// Refused: nothing refused: the first real purchase ends the grant whole, and later ones apply as on any account
func TestRealMoneyHistoryAfterAnAppStoreTestGrant(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-1", "orig-grant", token, now.Add(5*time.Minute)), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo_test" {
		t.Fatalf("the test grant: %+v %v", res, err)
	}
	r.pastGrant(t, id)
	r.shown(t, id, step{name: "the grant ended", marker: true, sub: "orig-grant"})

	paid := func(id_, orig string, expires time.Time) map[string]any {
		m := txn(id_, r.catalog.Solo.AppleProduct, token, now, expires)
		m["originalTransactionId"] = orig
		return m
	}
	paidUntil := time.Now().AddDate(0, 1, 0)
	if res, err := r.p.Purchased(ctx, decoded(t, paid("p-1", "orig-paid-1", paidUntil)), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("a real Solo: %+v %v", res, err)
	}
	r.shown(t, id, step{name: "a real Solo", solo: true, sub: "orig-paid-1"})

	r.lapse(t, "e-1", paid("p-2", "orig-paid-1", paidUntil))
	r.shown(t, id, step{name: "the real Solo expired", sub: "orig-paid-1"})

	if res, err := r.p.Purchased(ctx, decoded(t, paid("p-3", "orig-paid-2", time.Now().AddDate(0, 1, 0))), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("a second real Solo: %+v %v", res, err)
	}
	r.shown(t, id, step{name: "a second real Solo", solo: true, sub: "orig-paid-2"})
}

// note delivers Apple's notification of kind, carrying m, as its own notification.
func (r *rig) note(t *testing.T, kind, uuid string, m map[string]any) billing.Result {
	t.Helper()
	tx := decoded(t, m)
	res, err := r.p.Notify(context.Background(), appstore.Notification{NotificationType: kind, NotificationUUID: uuid}, &tx)
	if err != nil {
		t.Fatalf("%s for %s: %v", kind, tx.OriginalTransactionID, err)
	}
	return res
}

// Invariant: a paid App Store Solo is shown Solo through a failed renewal, its recovery and auto-renew turned off, and not
// after it expires, its grace period expires or it is revoked; a later Solo applies after each
// Category: money
// Attack: a state taken as an end would take a paying person's plan away; an end not taken would keep a plan nobody pays
// for, and an end that left something behind would show the next Solo as no plan
// Refused: an expiry sent twice ends the plan once
func TestAPaidSolosStatesOnTheAppStoreAreShownAsTheyHold(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	paid := func(id_, orig string, expires time.Time) map[string]any {
		m := txn(id_, r.catalog.Solo.AppleProduct, token, now, expires)
		m["originalTransactionId"] = orig
		return m
	}
	status := func(want string) {
		t.Helper()
		got, err := r.tenants.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if st := got.Metadata[billing.MetaBillingStatus]; st != want {
			t.Fatalf("billing status %v, want %s", st, want)
		}
	}
	buy := func(id_, orig string, expires time.Time) {
		t.Helper()
		if res, err := r.p.Purchased(ctx, decoded(t, paid(id_, orig, expires)), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
			t.Fatalf("%s: %+v %v", id_, res, err)
		}
	}

	first := time.Now().AddDate(0, 1, 0)
	buy("p-1", "orig-1", first)
	r.shown(t, id, step{name: "a real Solo", solo: true, sub: "orig-1"})
	r.note(t, appstore.DidFailToRenew, "n-fail", paid("p-1", "orig-1", first))
	r.shown(t, id, step{name: "a renewal failed", solo: true, sub: "orig-1"})
	status(billing.StatusPastDue)
	second := first.AddDate(0, 1, 0)
	r.note(t, appstore.DidRenew, "n-renew", paid("p-2", "orig-1", second))
	r.shown(t, id, step{name: "renewed", solo: true, sub: "orig-1"})
	status(billing.StatusActive)
	r.note(t, appstore.DidChangeRenewalStatus, "n-auto-renew-off", paid("p-2", "orig-1", second))
	r.shown(t, id, step{name: "auto-renew off", solo: true, sub: "orig-1"})
	r.lapse(t, "n-expired", paid("p-2", "orig-1", second))
	r.shown(t, id, step{name: "expired", sub: "orig-1"})
	status(billing.StatusCanceled)
	r.note(t, appstore.Expired, "n-expired-again", paid("p-2", "orig-1", second))
	r.shown(t, id, step{name: "its expiry, sent again", sub: "orig-1"})

	third := time.Now().AddDate(0, 1, 0)
	buy("p-3", "orig-2", third)
	r.shown(t, id, step{name: "bought again", solo: true, sub: "orig-2"})
	r.note(t, appstore.DidFailToRenew, "n-fail-2", paid("p-3", "orig-2", third))
	if res := r.note(t, appstore.GracePeriodExpired, "n-grace-expired", paid("p-3", "orig-2", third)); res.Action != "ended" {
		t.Fatalf("the grace period expired: %+v", res)
	}
	r.shown(t, id, step{name: "the grace period expired", sub: "orig-2"})
	status(billing.StatusCanceled)

	fourth := time.Now().AddDate(0, 1, 0)
	buy("p-4", "orig-3", fourth)
	r.shown(t, id, step{name: "bought a third time", solo: true, sub: "orig-3"})
	revoked := paid("p-4", "orig-3", fourth)
	revoked["revocationDate"] = now.UnixMilli()
	if res := r.note(t, appstore.Revoke, "n-revoke", revoked); res.Action != "ended" {
		t.Fatalf("revoked: %+v", res)
	}
	r.shown(t, id, step{name: "revoked", sub: "orig-3"})

	buy("p-5", "orig-4", time.Now().AddDate(0, 1, 0))
	r.shown(t, id, step{name: "bought after a revoke", solo: true, sub: "orig-4"})
}
