package appstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: an Apple refund takes back only the period it paid for
// Category: money
// Attack: Apple refunds an older renewal of a subscription the person has renewed since; KIFF matched the refund by the
// subscription alone and ended the plan, so the person lost a later period they still paid for
// Refused: a refund whose period ended before the latest recorded one is ignored and the plan stays as that period
// says; a refund of the latest period still ends it, and so does Apple's REVOKE, which takes the whole entitlement
func TestAnAppleRefundEndsOnlyThePeriodItPaidFor(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	solo := r.catalog.Solo.AppleProduct
	id, token := r.account(t, nil)
	notify := func(uuid, kind string, m map[string]any) billing.Result {
		t.Helper()
		tx := decoded(t, m)
		res, err := r.p.Notify(ctx, appstore.Notification{NotificationType: kind, NotificationUUID: uuid}, &tx)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return res
	}
	refunded := func(m map[string]any) map[string]any {
		m["revocationDate"] = now.UnixMilli()
		return m
	}
	isSolo := func(until time.Time) bool {
		t.Helper()
		got, _ := r.tenants.Get(ctx, id)
		return tenant.PlanFor(got).Canonical == tenant.PlanSolo && tenant.BillingSourceOf(got) == tenant.BillingApple &&
			got.Metadata[appstore.MetaExpiresAt] == until.Format(time.RFC3339)
	}

	// Two paid months: the first renewal's period ended before the second's.
	firstEnd, secondEnd := now.Add(time.Hour), now.Add(time.Hour).AddDate(0, 1, 0)
	first, second := firstEnd.AddDate(0, -1, 0), firstEnd
	if res := notify("n1", appstore.Subscribed, txn("t-1", solo, token, first, firstEnd)); res.Action != "solo" {
		t.Fatalf("subscribed: %+v", res)
	}
	if res := notify("n2", appstore.DidRenew, txn("t-2", solo, token, second, secondEnd)); res.Action != "solo" || !isSolo(secondEnd) {
		t.Fatalf("renewed: %+v", res)
	}

	// The first month refunded: only that money comes back. The second month stands.
	if res := notify("n3", appstore.Refund, refunded(txn("t-1", solo, token, first, firstEnd))); !res.Ignored || !isSolo(secondEnd) {
		t.Fatalf("an older renewal's refund: %+v", res)
	}

	// The latest month refunded: the plan ends.
	if res := notify("n4", appstore.Refund, refunded(txn("t-2", solo, token, second, secondEnd))); res.Action != "ended" {
		t.Fatalf("the latest period's refund: %+v", res)
	}

	// REVOKE takes the whole entitlement, whichever renewal it carries.
	id, token = r.account(t, nil)
	if res := notify("n5", appstore.Subscribed, txn("t-1", solo, token, first, firstEnd)); res.Action != "solo" {
		t.Fatalf("subscribed again: %+v", res)
	}
	if res := notify("n6", appstore.DidRenew, txn("t-2", solo, token, second, secondEnd)); res.Action != "solo" {
		t.Fatalf("renewed again: %+v", res)
	}
	if res := notify("n7", appstore.Revoke, refunded(txn("t-1", solo, token, first, firstEnd))); res.Action != "ended" {
		t.Fatalf("revoked: %+v", res)
	}

	// A refund that carries no expiry says no period, so it can't be told for an older one: it ends Solo, as before.
	id, token = r.account(t, nil)
	if res := notify("n11", appstore.Subscribed, txn("t-1", solo, token, first, firstEnd)); res.Action != "solo" {
		t.Fatalf("subscribed a fourth time: %+v", res)
	}
	if res := notify("n12", appstore.DidRenew, txn("t-2", solo, token, second, secondEnd)); res.Action != "solo" || !isSolo(secondEnd) {
		t.Fatalf("renewed a fourth time: %+v", res)
	}
	noExpiry := refunded(txn("t-1", solo, token, first, time.Time{}))
	noExpiry["type"] = appstore.TypeSubscription
	if res := notify("n13", appstore.Refund, noExpiry); res.Action != "ended" {
		t.Fatalf("a refund with no expiry: %+v", res)
	}

	// The older month's refund comes before the renewal that paid the next: it ends the plan then, as the latest
	// period recorded, and the renewal, when it comes, applies the paid month.
	id, token = r.account(t, nil)
	if res := notify("n8", appstore.Subscribed, txn("t-1", solo, token, first, firstEnd)); res.Action != "solo" {
		t.Fatalf("subscribed a third time: %+v", res)
	}
	if res := notify("n9", appstore.Refund, refunded(txn("t-1", solo, token, first, firstEnd))); res.Action != "ended" {
		t.Fatalf("refund before the renewal: %+v", res)
	}
	if res := notify("n10", appstore.DidRenew, txn("t-2", solo, token, second, secondEnd)); res.Action != "solo" || !isSolo(secondEnd) {
		t.Fatalf("the renewal after the refund: %+v", res)
	}
}
