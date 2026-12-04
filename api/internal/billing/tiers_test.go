package billing_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/tenant"
)

type fakeCharges map[string]billing.Charge

func (f fakeCharges) Charge(_ context.Context, id string) (billing.Charge, error) { return f[id], nil }

// fakeCancels records what was cancelled and refunded with Stripe.
type fakeCancels struct{ cancelled, refunded []string }

func (f *fakeCancels) CancelSubscription(_ context.Context, id string) error {
	f.cancelled = append(f.cancelled, id)
	return nil
}

func (f *fakeCancels) RefundInvoice(_ context.Context, id string) error {
	f.refunded = append(f.refunded, id)
	return nil
}

// The tier prices KIFF pinned at boot.
var pinned = billing.TierPrices{"price_plus": tenant.TierPlus, "price_max": tenant.TierMax}

// tierSub is a subscription on a tier's lookup key, at price ID priceID.
func tierSub(id, tenantID, key, priceID string, start, end time.Time) billing.Subscription {
	s := sub(id, tenantID, "active", key, 1, time.Time{}, start, end)
	s.Items.Data[0].Price.ID = priceID
	return s
}

// Solo Plus and Solo Max bought on the web: the tier is the subscription's
// price lookup key alone, written with the plan, with the tier before it in
// the history on a change; granted while the solo_tiers switch is on, or as a
// renewal of the tier already billed.
func TestSoloTiersFromStripe(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	subs := &fakeSubs{subs: map[string]billing.Subscription{}}
	on := true
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
		WithTiers(func(context.Context) bool { return on }).WithTierPrices(pinned)

	start, end := now, now.AddDate(0, 1, 0)
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloPlusMonthly, "price_plus", start, end)
	if res, err := p.Process(ctx, subEvent("evt_plus", "customer.subscription.created", "sub_t")); err != nil || res.Action != "solo" {
		t.Fatalf("plus: %+v %v", res, err)
	}
	if got := planOf(t, store, tt.ID); got.Canonical != tenant.PlanSolo {
		t.Fatalf("plan: %s", got.Canonical)
	}
	if got := metaOf(t, store, tt.ID, tenant.MetadataKeySoloTier); got != "plus" {
		t.Fatalf("tier: %q", got)
	}
	if got := metaOf(t, store, tt.ID, tenant.MetadataKeyBillingSource); got != string(tenant.BillingStripe) {
		t.Fatalf("source: %q", got)
	}

	// An upgrade to Max, its new period starting: Plus goes in the history, until then.
	start2, end2 := now.Add(48*time.Hour), now.Add(48*time.Hour).AddDate(0, 1, 0)
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloMaxMonthly, "price_max", start2, end2)
	if _, err := p.Process(ctx, subEvent("evt_max", "customer.subscription.updated", "sub_t")); err != nil {
		t.Fatal(err)
	}
	tn, err := store.Get(ctx, tt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := tenant.SoloTierOf(tn); got != tenant.TierMax {
		t.Fatalf("tier after the upgrade: %s", got)
	}
	if h := tenant.SoloTierHistory(tn); len(h) != 1 || h[0].Tier != tenant.TierPlus || !h[0].Until.Equal(start2) {
		t.Fatalf("history: %+v meta=%+v", h, tn.Metadata)
	}

	// With the switch off, the tier already billed still renews...
	on = false
	if res, err := p.Process(ctx, subEvent("evt_max_renews", "customer.subscription.updated", "sub_t")); err != nil || res.Unmapped {
		t.Fatalf("a renewal while off: %+v %v", res, err)
	}
	// ...but a new one isn't granted: nothing changes.
	store2, t2 := newTenantStoreWith(t, "beta")
	p2 := billing.NewProcessor(billing.NewMemoryStore(), store2, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
		WithTiers(func(context.Context) bool { return false }).WithTierPrices(pinned)
	subs.subs["sub_new"] = tierSub("sub_new", t2.ID, billing.PriceSoloPlusMonthly, "price_plus", start, end)
	if res, err := p2.Process(ctx, subEvent("evt_new_off", "customer.subscription.created", "sub_new")); err != nil || !res.Unmapped {
		t.Fatalf("a new tier while off: %+v %v", res, err)
	}
	if got := metaOf(t, store2, t2.ID, tenant.MetadataKeySoloTier); got != "" {
		t.Fatalf("a tier was granted while off: %q", got)
	}
	// Without WithTiers at all: the same, off.
	p3 := billing.NewProcessor(billing.NewMemoryStore(), store2, nil).WithSubscriptions(subs).WithTierPrices(pinned)
	if res, err := p3.Process(ctx, subEvent("evt_new_none", "customer.subscription.created", "sub_new")); err != nil || !res.Unmapped {
		t.Fatalf("no switch: %+v %v", res, err)
	}
}

// Only the deployment's Stripe mode: an event of the other mode changes
// nothing and isn't retried.
func TestStripeLivemode(t *testing.T) {
	ctx := context.Background()
	store, tt := newTenantStoreWith(t, "acme")
	subs := &fakeSubs{subs: map[string]billing.Subscription{}}
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloPlusMonthly, "price_plus", now, now.AddDate(0, 1, 0))
	bs := billing.NewMemoryStore()
	p := billing.NewProcessor(bs, store, nil).WithSubscriptions(subs).WithTiers(func(context.Context) bool { return true }).WithLivemode(true).WithTierPrices(pinned)

	test := subEvent("evt_test", "customer.subscription.created", "sub_t")
	if res, err := p.Process(ctx, test); err != nil || !res.Ignored {
		t.Fatalf("a test-mode event on live: %+v %v", res, err)
	}
	if got := metaOf(t, store, tt.ID, tenant.MetadataKeySoloTier); got != "" {
		t.Fatalf("a test-mode event granted: %q", got)
	}
	if res, _ := p.Process(ctx, test); !res.Duplicate {
		t.Fatalf("the other mode's event is recorded, not retried: %+v", res)
	}
	live := subEvent("evt_live", "customer.subscription.created", "sub_t")
	live.Livemode = true
	if res, err := p.Process(ctx, live); err != nil || res.Action != "solo" {
		t.Fatalf("a live event on live: %+v %v", res, err)
	}
}

// A refund of all of a Solo tier's invoice, or a lost dispute on it, takes the
// plan back, as the stores' REFUND does; a partial refund, or one on an
// account Stripe bills for something else, changes nothing.
func TestSoloTierTakenBack(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	var cancels *fakeCancels
	setup := func(priceKey string) (*billing.Processor, tenant.Store, string) {
		store, tt := newTenantStoreWith(t, "acme")
		priceID := map[string]string{billing.PriceSoloPlusMonthly: "price_plus", billing.PriceSoloMaxMonthly: "price_max"}[priceKey]
		s := sub("sub_t", tt.ID, "active", priceKey, 1, time.Time{}, now, now.AddDate(0, 1, 0))
		s.Items.Data[0].Price.ID = priceID
		subs := &fakeSubs{subs: map[string]billing.Subscription{"sub_t": s}}
		cancels = &fakeCancels{}
		p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
			WithTiers(func(context.Context) bool { return true }).WithTierPrices(pinned).WithCancels(cancels).
			WithCharges(fakeCharges{"ch_1": {ID: "ch_1", Customer: "cus_1", Invoice: "in_1"}})
		if _, err := p.Process(ctx, subEvent("evt_sub", "customer.subscription.created", "sub_t")); err != nil {
			t.Fatal(err)
		}
		return p, store, tt.ID
	}
	refund := func(id string, all bool) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.refunded"
		e.Data.Object.Customer, e.Data.Object.Invoice, e.Data.Object.Refunded = "cus_1", "in_1", all
		return e
	}

	p, store, id := setup(billing.PriceSoloPlusMonthly)
	if res, err := p.Process(ctx, refund("evt_partial", false)); err != nil || !res.Ignored {
		t.Fatalf("partial: %+v %v", res, err)
	}
	if got := planOf(t, store, id); got.Canonical != tenant.PlanSolo {
		t.Fatalf("a partial refund took the plan: %s", got.Canonical)
	}
	if res, err := p.Process(ctx, refund("evt_full", true)); err != nil || res.Action != "solo tier refunded" {
		t.Fatalf("full: %+v %v", res, err)
	}
	if got := planOf(t, store, id); got.Canonical != tenant.PlanTrial {
		t.Fatalf("a full refund kept the plan: %s", got.Canonical)
	}
	if got := metaOf(t, store, id, billing.MetaBillingStatus); got != billing.StatusCanceled {
		t.Fatalf("status: %q", got)
	}
	// The subscription is cancelled with Stripe in the same step: nothing charges again.
	if len(cancels.cancelled) != 1 || cancels.cancelled[0] != "sub_t" {
		t.Fatalf("not cancelled: %+v", cancels.cancelled)
	}

	// A lost dispute on the tier's invoice, read from its charge.
	p, store, id = setup(billing.PriceSoloMaxMonthly)
	var lost billing.Event
	lost.ID, lost.Type = "evt_lost", "charge.dispute.closed"
	lost.Data.Object.Status, lost.Data.Object.Charge = "lost", "ch_1"
	if res, err := p.Process(ctx, lost); err != nil || res.Action != "solo tier dispute lost" {
		t.Fatalf("lost dispute: %+v %v", res, err)
	}
	if got := planOf(t, store, id); got.Canonical != tenant.PlanTrial {
		t.Fatalf("a lost dispute kept the plan: %s", got.Canonical)
	}
	if len(cancels.cancelled) != 1 {
		t.Fatalf("a lost dispute didn't cancel: %+v", cancels.cancelled)
	}

	// Company's invoice refunded: nothing here changes it.
	p, store, id = setup(billing.PriceTeamMonthly)
	if res, err := p.Process(ctx, refund("evt_team", true)); err != nil || !res.Ignored {
		t.Fatalf("team: %+v %v", res, err)
	}
	if got := planOf(t, store, id); got.Canonical != tenant.PlanTeam {
		t.Fatalf("team's plan changed: %s", got.Canonical)
	}
}

// The tier is the price's lookup key alone, and only KIFF's two keys sell one.
func TestTierPrices(t *testing.T) {
	for plan, key := range map[string]string{"solo_plus": billing.PriceSoloPlusMonthly, "solo_max": billing.PriceSoloMaxMonthly} {
		if got, ok := billing.TierPrice(plan); !ok || got != key {
			t.Fatalf("%s: %q %v", plan, got, ok)
		}
	}
	for _, plan := range []string{"", "solo", "team", "plus", "kiff_solo_plus_monthly", "solo_plus "} {
		if _, ok := billing.TierPrice(plan); ok {
			t.Fatalf("%q sold a tier", plan)
		}
	}
	now := time.Now()
	for key, want := range map[string]tenant.SoloTier{billing.PriceSoloPlusMonthly: tenant.TierPlus, billing.PriceSoloMaxMonthly: tenant.TierMax} {
		if _, got, ok := sub("s", "t", "active", key, 1, time.Time{}, now, now).TierItem(); !ok || got != want {
			t.Fatalf("%s: %s %v", key, got, ok)
		}
	}
	for _, key := range []string{billing.PriceSoloMonthly, billing.PriceTeamMonthly, "price_evil"} {
		if _, _, ok := sub("s", "t", "active", key, 1, time.Time{}, now, now).TierItem(); ok {
			t.Fatalf("%s names a tier", key)
		}
	}
	if plan, _, _ := sub("s", "t", "active", billing.PriceSoloMaxMonthly, 1, time.Time{}, now, now).Plan(); plan != "solo" {
		t.Fatalf("a tier's plan: %q", plan)
	}
}

// A tier's lookup key on a price KIFF didn't pin (moved by transfer_lookup_key,
// say), or with the Stripe mode unknown, grants nothing.
func TestSoloTierOnlyForPinnedPrices(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		priceID string
		unknown bool
	}{"unpinned": {"price_moved", false}, "the other tier's id": {"price_max", false}, "mode unknown": {"price_plus", true}} {
		store, tt := newTenantStoreWith(t, "acme")
		subs := &fakeSubs{subs: map[string]billing.Subscription{"sub_t": tierSub("sub_t", tt.ID, billing.PriceSoloPlusMonthly, c.priceID, now, now.AddDate(0, 1, 0))}}
		p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).
			WithTiers(func(context.Context) bool { return true }).WithTierPrices(pinned)
		if c.unknown {
			p.WithModeUnknown()
		}
		if res, err := p.Process(ctx, subEvent("evt", "customer.subscription.created", "sub_t")); err != nil || !res.Unmapped {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if got := metaOf(t, store, tt.ID, tenant.MetadataKeySoloTier); got != "" {
			t.Fatalf("%s: a tier was granted: %q", name, got)
		}
	}
}

// Solo on the web (one offering everywhere) is pinned as the tiers are: a new
// Solo is granted only on the price KIFF resolved for kiff_solo_monthly, never
// on whatever price that key was moved to, nor with the Stripe mode unknown. An
// account Stripe already bills at Solo renews as before.
func TestSoloOnlyForItsPinnedPrice(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 22, 0, 0, 0, time.UTC)
	withSolo := billing.TierPrices{"price_solo": tenant.TierSolo, "price_plus": tenant.TierPlus, "price_max": tenant.TierMax}
	for name, c := range map[string]struct {
		priceID string
		unknown bool
		already bool
		granted bool
	}{
		"pinned":                 {"price_solo", false, false, true},
		"unpinned":               {"price_moved", false, false, false},
		"a tier's id":            {"price_plus", false, false, false},
		"mode unknown":           {"price_solo", true, false, false},
		"a renewal, price moved": {"price_moved", false, true, true},
	} {
		store, tt := newTenantStoreWith(t, "acme")
		if c.already {
			for k, v := range map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive,
				billing.MetaStripeSubscriptionID: "sub_s"} {
				if err := store.SetMetadata(ctx, tt.ID, k, v); err != nil {
					t.Fatal(err)
				}
			}
		}
		subs := &fakeSubs{subs: map[string]billing.Subscription{"sub_s": tierSub("sub_s", tt.ID, billing.PriceSoloMonthly, c.priceID, now, now.AddDate(0, 1, 0))}}
		p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithTierPrices(withSolo)
		if c.unknown {
			p.WithModeUnknown()
		}
		res, err := p.Process(ctx, subEvent("evt", "customer.subscription.created", "sub_s"))
		if err != nil || res.Unmapped == c.granted {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if got := planOf(t, store, tt.ID).Canonical == tenant.PlanSolo; got != c.granted {
			t.Fatalf("%s: solo granted %v", name, got)
		}
	}
	for plan, key := range map[string]string{"solo": billing.PriceSoloMonthly, "solo_plus": billing.PriceSoloPlusMonthly, "solo_max": billing.PriceSoloMaxMonthly} {
		if got, ok := billing.WebPlanPrice(plan); !ok || got != key {
			t.Fatalf("%s on the web: %q %v", plan, got, ok)
		}
	}
	for _, plan := range []string{"", "team", "solo ", "Solo", "kiff_solo_monthly", "plus"} {
		if _, ok := billing.WebPlanPrice(plan); ok {
			t.Fatalf("%q sold on the web as Solo", plan)
		}
	}
}

// Two checkouts paid on one account make two subscriptions: the second is
// cancelled and its first invoice refunded, never applied, and its end
// changes nothing.
func TestSecondStripeSubscriptionIsCancelled(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	first := tierSub("sub_a", tt.ID, billing.PriceSoloPlusMonthly, "price_plus", now, now.AddDate(0, 1, 0))
	second := tierSub("sub_b", tt.ID, billing.PriceSoloMaxMonthly, "price_max", now, now.AddDate(0, 1, 0))
	second.LatestInvoice = "in_b"
	subs := &fakeSubs{subs: map[string]billing.Subscription{"sub_a": first, "sub_b": second}}
	cancels := &fakeCancels{}
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
		WithTiers(func(context.Context) bool { return true }).WithTierPrices(pinned).WithCancels(cancels)
	if res, err := p.Process(ctx, subEvent("evt_a", "customer.subscription.created", "sub_a")); err != nil || res.Action != "solo" {
		t.Fatalf("first: %+v %v", res, err)
	}
	if res, err := p.Process(ctx, subEvent("evt_b", "customer.subscription.created", "sub_b")); err != nil || !res.Unmapped {
		t.Fatalf("second: %+v %v", res, err)
	}
	if got := metaOf(t, store, tt.ID, tenant.MetadataKeySoloTier); got != "plus" {
		t.Fatalf("the second changed the tier: %q", got)
	}
	if got := metaOf(t, store, tt.ID, billing.MetaStripeSubscriptionID); got != "sub_a" {
		t.Fatalf("the second became the recorded one: %q", got)
	}
	if len(cancels.cancelled) != 1 || cancels.cancelled[0] != "sub_b" || len(cancels.refunded) != 1 || cancels.refunded[0] != "in_b" {
		t.Fatalf("not cancelled and refunded: %+v", cancels)
	}
	// Its end, once Stripe cancels it, leaves the plan.
	second.Status = "canceled"
	subs.subs["sub_b"] = second
	if res, err := p.Process(ctx, subEvent("evt_b_end", "customer.subscription.deleted", "sub_b")); err != nil || !res.Ignored {
		t.Fatalf("the second's end: %+v %v", res, err)
	}
	if got := planOf(t, store, tt.ID); got.Canonical != tenant.PlanSolo {
		t.Fatalf("the second's end ended the plan: %s", got.Canonical)
	}
}

// A tier changed in place on kiff.dev (POST /v1/me/billing/tier): the tier is
// set from the subscription as Stripe has it once the change is in effect,
// never before. An upgrade whose invoice isn't paid leaves the subscription's
// price as it was (pending_if_incomplete), so nothing changes; once paid, its
// new period starts and the tier is the new price's; a replayed event changes
// nothing more; a downgrade comes with the schedule's next phase.
func TestTierChangedInPlace(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	subs := &fakeSubs{subs: map[string]billing.Subscription{}}
	all := billing.TierPrices{"price_solo": tenant.TierSolo, "price_plus": tenant.TierPlus, "price_max": tenant.TierMax}
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
		WithTiers(func(context.Context) bool { return true }).WithTierPrices(all)
	tierNow := func() (tenant.SoloTier, []tenant.SoloTierChange, string) {
		t.Helper()
		tn, err := store.Get(ctx, tt.ID)
		if err != nil {
			t.Fatal(err)
		}
		from, _ := tn.Metadata[tenant.MetadataKeyPeriodStart].(string)
		return tenant.SoloTierOf(tn), tenant.SoloTierHistory(tn), from
	}

	start, end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloPlusMonthly, "price_plus", start, end)
	if _, err := p.Process(ctx, subEvent("evt_1", "customer.subscription.created", "sub_t")); err != nil {
		t.Fatal(err)
	}

	// Upgrade asked, invoice unpaid: Stripe holds the change, the price is
	// still Plus's. The event changes nothing.
	held := tierSub("sub_t", tt.ID, billing.PriceSoloPlusMonthly, "price_plus", start, end)
	held.PendingUpdate = &struct {
		ExpiresAt int64 `json:"expires_at"`
	}{ExpiresAt: now.Add(23 * time.Hour).Unix()}
	subs.subs["sub_t"] = held
	if _, err := p.Process(ctx, subEvent("evt_2", "customer.subscription.updated", "sub_t")); err != nil {
		t.Fatal(err)
	}
	if tier, h, from := tierNow(); tier != tenant.TierPlus || len(h) != 0 || from != start.Format(time.RFC3339) {
		t.Fatalf("unpaid upgrade: %s %+v %s", tier, h, from)
	}

	// Paid: a new period from today, at Max. Plus is history until today.
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloMaxMonthly, "price_max", now, now.AddDate(0, 1, 0))
	for _, evt := range []string{"evt_3", "evt_3_again", "evt_3_paid"} {
		if _, err := p.Process(ctx, subEvent(evt, "customer.subscription.updated", "sub_t")); err != nil {
			t.Fatal(err)
		}
	}
	tier, h, from := tierNow()
	if tier != tenant.TierMax || from != now.Format(time.RFC3339) || len(h) != 1 || h[0].Tier != tenant.TierPlus || !h[0].Until.Equal(now) {
		t.Fatalf("paid upgrade, replayed: %s %+v %s", tier, h, from)
	}

	// A downgrade to Solo at period end: nothing until the schedule's next
	// phase starts, then Solo, Max in the history.
	next := now.AddDate(0, 1, 0)
	subs.subs["sub_t"] = tierSub("sub_t", tt.ID, billing.PriceSoloMonthly, "price_solo", next, next.AddDate(0, 1, 0))
	if _, err := p.Process(ctx, subEvent("evt_4", "customer.subscription.updated", "sub_t")); err != nil {
		t.Fatal(err)
	}
	tier, h, _ = tierNow()
	if tier != tenant.TierSolo || len(h) != 2 || h[1].Tier != tenant.TierMax || !h[1].Until.Equal(next) {
		t.Fatalf("downgrade: %s %+v", tier, h)
	}
}
