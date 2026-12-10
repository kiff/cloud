package playstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/operatoralerts"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/playstore/playstoretest"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A purchase history is one account taken through the store's steps in order, its plan read after each as the app is
// shown it: meter.KindOf, which /v1/offering's `current` follows. A test that starts from one prepared state and makes one
// purchase can't see a step that leaves something behind for a later one.

// historyRig is grantRig with Play's own processor kept, so a step can list the account as the review accounts are.
func historyRig(t *testing.T) (*rig, *appstore.Processor, *appstore.Processor) {
	t.Helper()
	r := newRig(t)
	grants := &appstore.MemoryTestGrants{}
	play := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTestGrants(grants, operatoralerts.NewMemoryStore())
	r.b = playstore.NewBilling(r.play.Client(t), play, r.accounts, r.tenants, r.purchases, r.catalog, nil).WithClock(func() time.Time { return now })
	apple := appstore.NewProcessor(r.tenants, r.accounts, r.ledger, r.catalog, billing.NewMemoryStore(), nil).
		WithCredits(r.ledger).WithTestGrants(grants, nil)
	return r, play, apple
}

// shownStep reads the account after one step of its history: whether the app is shown Solo, whether a test grant's
// marker is on it, the Play subscription last recorded on it ("" for none; an end keeps it), and who bills a Solo.
type shownStep struct {
	name     string
	solo     bool
	marker   bool
	purchase string
	billed   tenant.BillingSource
}

func (r *rig) shown(t *testing.T, id string, s shownStep) {
	t.Helper()
	got := r.get(t, id)
	kind, _ := meter.KindOf(got)
	if (kind == meter.BalanceSolo) != s.solo {
		t.Fatalf("%s: shown %v (plan %v, marker %v), want Solo %v", s.name, kind, got.Metadata[tenant.MetadataKeyPlan],
			got.Metadata[tenant.MetadataKeyStoreTestUntil], s.solo)
	}
	if marker := got.Metadata[tenant.MetadataKeyStoreTestUntil]; (marker != nil && marker != "") != s.marker {
		t.Fatalf("%s: test grant marker %v, want one %v", s.name, marker, s.marker)
	}
	if p := got.Metadata[playstore.MetaPurchaseToken]; p != s.purchase && !(s.purchase == "" && (p == nil || p == "")) {
		t.Fatalf("%s: subscription %v, want %q", s.name, p, s.purchase)
	}
	if billed := s.billed; s.solo && billed == "" {
		billed = tenant.BillingGoogle
		if tenant.BillingSourceOf(got) != billed {
			t.Fatalf("%s: billed by %q, want %q", s.name, tenant.BillingSourceOf(got), billed)
		}
	}
}

// grantAt puts the test grant's end where the plan's reads see it: they use the real clock, the rig's is fixed.
func (r *rig) grantAt(t *testing.T, id string, end time.Time) {
	t.Helper()
	if err := r.tenants.SetMetadata(context.Background(), id, tenant.MetadataKeyStoreTestUntil, end.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
}

// buy has Play hold an active Solo under purchase, a licence tester's when test, and the app send it.
func (r *rig) buy(t *testing.T, id, token, purchase string, test bool, end time.Time, want string) {
	t.Helper()
	s := playstoretest.Subscription(r.solo, playstore.StateActive, token, now, end)
	if test {
		s["testPurchase"] = map[string]any{}
	}
	r.play.SetSubscription(purchase, s)
	if out, err := r.b.Purchased(context.Background(), r.solo, purchase, appstore.Caller{TenantID: id}); err != nil || out.Action != want {
		t.Fatalf("%s: %+v %v, want %s", purchase, out, err, want)
	}
}

// hold has Play hold purchase in state until end, a licence tester's when test.
func (r *rig) hold(purchase, token, state string, test bool, end time.Time) {
	s := playstoretest.Subscription(r.solo, state, token, now, end)
	if test {
		s["testPurchase"] = map[string]any{}
	}
	r.play.SetSubscription(purchase, s)
}

// notice delivers Play's notification of kind on purchase, as its own message.
func (r *rig) notice(t *testing.T, purchase string, kind int, message string) playstore.Outcome {
	t.Helper()
	n := subNote(purchase, kind)
	n.MessageID = message
	out, err := r.b.Notify(context.Background(), n)
	if err != nil {
		t.Fatalf("%s, notification %d: %v", purchase, kind, err)
	}
	return out
}

// lapse ends a Play subscription as Play does: the subscription expired at the end recorded, then Play's notification.
func (r *rig) lapse(t *testing.T, id, token, purchase string, test bool, end time.Time) {
	t.Helper()
	r.hold(purchase, token, playstore.StateExpired, test, end)
	r.notice(t, purchase, playstore.SubExpired, "m-expired-"+purchase)
	r.lapsed(t, id, purchase)
}

// lapsed reads what an end leaves: no Solo, and its billing status no longer active (an account's keys read after an
// expiry once showed billing_status active).
func (r *rig) lapsed(t *testing.T, id, purchase string) {
	t.Helper()
	if st := r.metaOf(t, id, billing.MetaBillingStatus); st == billing.StatusActive || st == billing.StatusPastDue {
		t.Fatalf("%s ended: billing status %v", purchase, st)
	}
}

// Invariant: a Play licence tester's account, taken through a test grant, its end, being listed, a test Solo, that Solo's
// expiry and a fresh Solo, is shown Solo exactly when it holds one
// Category: money
// Attack: a test grant's marker left behind by one step made a later Solo read as the trial: the purchase was applied and the
// app showed no plan. Each step was tested alone, from a state set up for it, so none saw it
// Refused: nothing refused: each purchase applies, each expiry ends the plan, and the app is shown what the account holds
func TestALicenceTestersHistoryIsShownAsItHolds(t *testing.T) {
	r, play, _ := historyRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	r.shown(t, id, shownStep{name: "a fresh account"})

	r.buy(t, id, token, "tst-grant", true, now.Add(5*time.Minute), "solo_test")
	r.grantAt(t, id, time.Now().Add(time.Hour))
	r.shown(t, id, shownStep{name: "the test grant", solo: true, marker: true, purchase: "tst-grant"})

	r.grantAt(t, id, time.Now().Add(-48*time.Hour))
	r.shown(t, id, shownStep{name: "the grant ended", marker: true, purchase: "tst-grant"})

	play.WithSandboxAccounts(id)
	listedUntil := time.Now().Add(5 * time.Minute)
	r.buy(t, id, token, "tst-listed", true, listedUntil, "solo")
	r.shown(t, id, shownStep{name: "listed, a test Solo", solo: true, purchase: "tst-listed"})

	// Another Google account's subscription on it, not linked to the one billing it, is a second subscription.
	r.hold("tst-other", token, playstore.StateActive, true, listedUntil)
	if _, err := r.b.Purchased(context.Background(), r.solo, "tst-other", appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrBilledElsewhere) {
		t.Fatalf("an unlinked second subscription: %v", err)
	}
	r.shown(t, id, shownStep{name: "an unlinked second subscription refused", solo: true, purchase: "tst-listed"})

	// A plan change (or a resubscription) on Play is a new token linked to the one it replaces.
	linkedUntil := time.Now().Add(10 * time.Minute)
	linked := playstoretest.Subscription(r.solo, playstore.StateActive, token, now, linkedUntil)
	linked["testPurchase"], linked["linkedPurchaseToken"] = map[string]any{}, "tst-listed"
	r.play.SetSubscription("tst-linked", linked)
	if out, err := r.b.Purchased(context.Background(), r.solo, "tst-linked", appstore.Caller{TenantID: id}); err != nil || out.Action != "solo" {
		t.Fatalf("the linked token: %+v %v", out, err)
	}
	r.shown(t, id, shownStep{name: "the linked token", solo: true, purchase: "tst-linked"})
	// The replaced token's own expiry ends nothing.
	r.hold("tst-listed", token, playstore.StateExpired, true, listedUntil)
	r.notice(t, "tst-listed", playstore.SubExpired, "m-expired-tst-listed")
	r.shown(t, id, shownStep{name: "the replaced token expired", solo: true, purchase: "tst-linked"})

	r.lapse(t, id, token, "tst-linked", true, linkedUntil)
	r.shown(t, id, shownStep{name: "that Solo expired", purchase: "tst-linked"})
	// Play may send an expiry twice, seconds apart: the second changes nothing.
	r.notice(t, "tst-linked", playstore.SubExpired, "m-expired-again")
	r.shown(t, id, shownStep{name: "its expiry, sent again", purchase: "tst-linked"})

	r.buy(t, id, token, "tst-fresh", true, time.Now().Add(5*time.Minute), "solo")
	r.shown(t, id, shownStep{name: "a fresh Solo", solo: true, purchase: "tst-fresh"})
}

// Invariant: an account that had a test grant from either store, then pays on Play, is shown Solo while it pays, after an
// expiry too
// Category: money
// Attack: the grant's marker, left behind by real money, would make a paid Solo read as the trial: the person pays and is shown
// no plan
// Refused: nothing refused: the first real purchase ends the grant whole, and later ones apply as on any account
func TestRealMoneyHistoryAfterATestGrant(t *testing.T) {
	ctx := context.Background()
	for name, grant := range map[string]func(t *testing.T, r *rig, apple *appstore.Processor, id, token string){
		"a Play grant": func(t *testing.T, r *rig, _ *appstore.Processor, id, token string) {
			r.buy(t, id, token, "tst-grant", true, now.Add(5*time.Minute), "solo_test")
		},
		"an App Store grant": func(t *testing.T, r *rig, apple *appstore.Processor, id, token string) {
			if res, err := apple.PurchasedAs(ctx, "", appstore.Transaction{TransactionID: "a-1", OriginalTransactionID: "orig-sb", ProductID: r.catalog.Solo.AppleProduct,
				Type: appstore.TypeSubscription, PurchaseDate: now.UnixMilli(), ExpiresDate: now.Add(time.Hour).UnixMilli(), AppAccountToken: token,
				Environment: appstore.EnvSandbox, Quantity: 1}, appstore.Caller{TenantID: id}); err != nil || res.Action != "solo_test" {
				t.Fatalf("the App Store grant: %+v %v", res, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, apple := historyRig(t)
			id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
			grant(t, r, apple, id, token)
			r.grantAt(t, id, time.Now().Add(-48*time.Hour))
			r.shown(t, id, shownStep{name: "the grant ended", marker: true, purchase: map[string]string{"a Play grant": "tst-grant"}[name]})

			paidUntil := time.Now().AddDate(0, 1, 0)
			r.buy(t, id, token, "paid-1", false, paidUntil, "solo")
			r.shown(t, id, shownStep{name: "a real Solo", solo: true, purchase: "paid-1"})

			r.lapse(t, id, token, "paid-1", false, paidUntil)
			r.shown(t, id, shownStep{name: "the real Solo expired", purchase: "paid-1"})

			r.buy(t, id, token, "paid-2", false, time.Now().AddDate(0, 1, 0), "solo")
			r.shown(t, id, shownStep{name: "a second real Solo", solo: true, purchase: "paid-2"})
		})
	}
}

// Invariant: a paid Play Solo is shown Solo through Play's grace period, its recovery, a renewal turned off and an account
// hold, and not after it expires or is paused; a renewal older than the period recorded changes nothing
// Category: money
// Attack: a state taken as an end (or an end taken as a state) would take a paying person's plan away, or keep one after it
// ended; a late renewal would move the period back
// Refused: an older renewal is ignored; an expiry sent twice ends the plan once
func TestAPaidSolosStatesOnPlayAreShownAsItHolds(t *testing.T) {
	r, _, _ := historyRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	status := func(want string) {
		t.Helper()
		if st := r.metaOf(t, id, billing.MetaBillingStatus); st != want {
			t.Fatalf("billing status %v, want %s", st, want)
		}
	}
	first := time.Now().AddDate(0, 1, 0)
	r.buy(t, id, token, "paid-1", false, first, "solo")
	r.shown(t, id, shownStep{name: "a real Solo", solo: true, purchase: "paid-1"})
	status(billing.StatusActive)

	r.hold("paid-1", token, playstore.StateInGrace, false, first)
	r.notice(t, "paid-1", playstore.SubInGracePeriod, "m-grace")
	r.shown(t, id, shownStep{name: "in grace", solo: true, purchase: "paid-1"})
	status(billing.StatusPastDue)

	second := first.AddDate(0, 1, 0)
	r.hold("paid-1", token, playstore.StateActive, false, second)
	r.notice(t, "paid-1", playstore.SubRecovered, "m-recovered")
	r.shown(t, id, shownStep{name: "recovered", solo: true, purchase: "paid-1"})
	status(billing.StatusActive)
	if got := r.metaOf(t, id, playstore.MetaExpiresAt); got != second.UTC().Format(time.RFC3339) {
		t.Fatalf("the recovered period: %v", got)
	}

	// A renewal that arrives late, its period older than the one recorded.
	r.hold("paid-1", token, playstore.StateActive, false, first)
	if out := r.notice(t, "paid-1", playstore.SubRenewed, "m-late"); !out.Ignored {
		t.Fatalf("a late renewal: %+v", out)
	}
	if got := r.metaOf(t, id, playstore.MetaExpiresAt); got != second.UTC().Format(time.RFC3339) {
		t.Fatalf("a late renewal moved the period: %v", got)
	}

	r.hold("paid-1", token, playstore.StateCanceled, false, second)
	r.notice(t, "paid-1", playstore.SubCanceled, "m-canceled")
	r.shown(t, id, shownStep{name: "renewal off, inside the period", solo: true, purchase: "paid-1"})

	r.hold("paid-1", token, playstore.StateOnHold, false, second)
	r.notice(t, "paid-1", playstore.SubOnHold, "m-on-hold")
	r.shown(t, id, shownStep{name: "on hold", solo: true, purchase: "paid-1"})
	status(billing.StatusPastDue)

	r.lapse(t, id, token, "paid-1", false, second)
	r.shown(t, id, shownStep{name: "expired", purchase: "paid-1"})

	third := time.Now().AddDate(0, 1, 0)
	r.buy(t, id, token, "paid-2", false, third, "solo")
	r.shown(t, id, shownStep{name: "bought again", solo: true, purchase: "paid-2"})
	r.hold("paid-2", token, playstore.StatePaused, false, third)
	r.notice(t, "paid-2", playstore.SubPaused, "m-paused")
	r.lapsed(t, id, "paid-2")
	r.shown(t, id, shownStep{name: "paused", purchase: "paid-2"})
}

// Invariant: a refund of a listed account's test Solo, after a test grant, takes the plan back; a later Solo applies
// Category: money
// Attack: a refund that left the grant's marker behind, or left the plan, would show the next Solo as the trial, or keep a
// refunded Solo
// Refused: the refunded Solo's plan
func TestARefundInALicenceTestersHistory(t *testing.T) {
	r, play, _ := historyRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	r.buy(t, id, token, "tst-grant", true, now.Add(5*time.Minute), "solo_test")
	r.grantAt(t, id, time.Now().Add(-48*time.Hour))
	play.WithSandboxAccounts(id)
	until := time.Now().Add(5 * time.Minute)
	r.buy(t, id, token, "tst-listed", true, until, "solo")
	r.shown(t, id, shownStep{name: "listed, a test Solo", solo: true, purchase: "tst-listed"})

	r.hold("tst-listed", token, playstore.StateExpired, true, until)
	r.notice(t, "tst-listed", playstore.SubRevoked, "m-revoked")
	r.lapsed(t, id, "tst-listed")
	r.shown(t, id, shownStep{name: "refunded", purchase: "tst-listed"})

	r.buy(t, id, token, "tst-again", true, time.Now().Add(5*time.Minute), "solo")
	r.shown(t, id, shownStep{name: "bought again", solo: true, purchase: "tst-again"})
}

// Invariant: a Solo's purchase applies the same whether the app's call or Play's notification comes first
// Category: money
// Attack: the second of the two, for the same token, read as a second subscription or as an older event, would refuse or undo
// the purchase
// Refused: nothing refused: the second is the same purchase
func TestAPlaySolosTwoArrivalsInEitherOrder(t *testing.T) {
	r, _, _ := historyRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	until := time.Now().AddDate(0, 1, 0)
	r.hold("paid-1", token, playstore.StateActive, false, until)
	r.notice(t, "paid-1", playstore.SubPurchased, "m-purchased")
	r.shown(t, id, shownStep{name: "Play's notification first", solo: true, purchase: "paid-1"})
	if _, err := r.b.Purchased(context.Background(), r.solo, "paid-1", appstore.Caller{TenantID: id}); err != nil {
		t.Fatalf("the app's call second: %v", err)
	}
	r.shown(t, id, shownStep{name: "the app's call second", solo: true, purchase: "paid-1"})

	other, otherToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	r.buy(t, other, otherToken, "paid-2", false, until, "solo")
	r.notice(t, "paid-2", playstore.SubPurchased, "m-purchased-2")
	r.shown(t, other, shownStep{name: "the app's call first, Play's notification second", solo: true, purchase: "paid-2"})
}
