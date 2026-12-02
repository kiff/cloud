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
		WithTiers(func(context.Context) bool { return on })

	start, end := now, now.AddDate(0, 1, 0)
	subs.subs["sub_t"] = sub("sub_t", tt.ID, "active", billing.PriceSoloPlusMonthly, 1, time.Time{}, start, end)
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
	subs.subs["sub_t"] = sub("sub_t", tt.ID, "active", billing.PriceSoloMaxMonthly, 1, time.Time{}, start2, end2)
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
		WithTiers(func(context.Context) bool { return false })
	subs.subs["sub_new"] = sub("sub_new", t2.ID, "active", billing.PriceSoloPlusMonthly, 1, time.Time{}, start, end)
	if res, err := p2.Process(ctx, subEvent("evt_new_off", "customer.subscription.created", "sub_new")); err != nil || !res.Unmapped {
		t.Fatalf("a new tier while off: %+v %v", res, err)
	}
	if got := metaOf(t, store2, t2.ID, tenant.MetadataKeySoloTier); got != "" {
		t.Fatalf("a tier was granted while off: %q", got)
	}
	// Without WithTiers at all: the same, off.
	p3 := billing.NewProcessor(billing.NewMemoryStore(), store2, nil).WithSubscriptions(subs)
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
	subs.subs["sub_t"] = sub("sub_t", tt.ID, "active", billing.PriceSoloPlusMonthly, 1, time.Time{}, now, now.AddDate(0, 1, 0))
	bs := billing.NewMemoryStore()
	p := billing.NewProcessor(bs, store, nil).WithSubscriptions(subs).WithTiers(func(context.Context) bool { return true }).WithLivemode(true)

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
	setup := func(priceKey string) (*billing.Processor, tenant.Store, string) {
		store, tt := newTenantStoreWith(t, "acme")
		subs := &fakeSubs{subs: map[string]billing.Subscription{"sub_t": sub("sub_t", tt.ID, "active", priceKey, 1, time.Time{}, now, now.AddDate(0, 1, 0))}}
		p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
			WithTiers(func(context.Context) bool { return true }).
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
	for key, want := range map[string]tenant.SoloTier{billing.PriceSoloPlusMonthly: tenant.TierPlus, billing.PriceSoloMaxMonthly: tenant.TierMax,
		billing.PriceSoloMonthly: tenant.TierSolo, billing.PriceTeamMonthly: tenant.TierSolo, "price_evil": tenant.TierSolo} {
		s := sub("s", "t", "active", key, 1, time.Time{}, now, now)
		if got := s.Tier(); got != want {
			t.Fatalf("%s: %s", key, got)
		}
	}
	if plan, _, _ := sub("s", "t", "active", billing.PriceSoloMaxMonthly, 1, time.Time{}, now, now).Plan(); plan != "solo" {
		t.Fatalf("a tier's plan: %q", plan)
	}
}
