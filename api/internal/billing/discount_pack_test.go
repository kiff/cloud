package billing_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
)

// Invariant: a pack sold at a discount grants credits only at the account's own rate, as KIFF set it
// Category: money
// Attack: a session at another account's rate, a rate that doesn't cover packs or wasn't in force, a coupon or
// promotion code KIFF didn't put on it, or a total below the rate's, buys the pack's credits for less
// Refused: each is recorded for reconciliation and grants nothing; only the rate's own coupon on this account, in force
// when the session was made, at the table's subtotal and the rate's total, grants the table's credits
func TestCreditPackSoldAtTheAccountsRate(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	_, other := newTenantStoreWith(t, "other")
	credits := func(l *packs.Memory) (n int64) {
		cs, _ := l.CreditPacks(ctx, tt.ID)
		for _, c := range cs {
			n += c.CreditsLeft
		}
		return n
	}
	rates := billing.NewMemoryDiscounts()
	rate := func(rates *billing.MemoryDiscounts, id, tenantID, covers string, starts, ends time.Time) {
		if err := rates.Create(ctx, billing.Discount{ID: id, TenantID: tenantID, Rate: 10, Covers: covers, StartsAt: starts, EndsAt: ends, Why: "nonprofit", SetBy: "op"}); err != nil {
			t.Fatal(err)
		}
		if err := rates.SetCoupon(ctx, id, "coupon_"+id); err != nil {
			t.Fatal(err)
		}
	}
	rate(rates, "disc_ours", tt.ID, billing.CoversBoth, now.AddDate(0, -1, 0), now.AddDate(0, 2, 0))
	rate(rates, "disc_theirs", other.ID, billing.CoversPacks, now.AddDate(0, -1, 0), now.AddDate(0, 2, 0))

	ledger := packs.NewMemory()
	lines := fakeLines{}
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c1500": "credits-1500"}, lines).WithDiscounts(rates).WithClock(func() time.Time { return now })
	at := billing.Discounted(2984, 10)
	// sold is a paid 1,500 session at disc's coupon, made at made.
	sold := func(id, disc, coupon string, total int64, made time.Time) billing.Event {
		e := packEvent(id, "checkout.session.completed", tt.ID, "credits-1500", "pi_"+id, "paid")
		o := &e.Data.Object
		o.AmountSubtotal, o.AmountTotal, o.Currency, o.Created = 2984, total, "eur", made.Unix()
		if disc != "" {
			o.Metadata[billing.MetaDiscount] = disc
		}
		if coupon != "" {
			o.Discounts = []billing.SessionDiscount{{Coupon: billing.StripeRef(coupon)}}
		}
		lines["cs_"+id] = []string{"price_c1500"}
		return e
	}
	for name, e := range map[string]billing.Event{
		"a coupon with no rate named": sold("evt_nometa", "", "coupon_disc_ours", at[0], now),
		"a rate KIFF doesn't keep":    sold("evt_gone", "disc_nope", "coupon_disc_ours", at[0], now),
		"another account's rate":      sold("evt_theirs", "disc_theirs", "coupon_disc_theirs", at[0], now),
		"made before the rate":        sold("evt_early", "disc_ours", "coupon_disc_ours", at[0], now.AddDate(0, -2, 0)),
		"made after its end":          sold("evt_late", "disc_ours", "coupon_disc_ours", at[0], now.AddDate(0, 3, 0)),
		"another coupon":              sold("evt_coupon", "disc_ours", "coupon_hand_made", at[0], now),
		"no coupon at all":            sold("evt_none", "disc_ours", "", at[0], now),
		"below the rate's total":      sold("evt_cheap", "disc_ours", "coupon_disc_ours", at[0]-1, now),
		"a promotion code": func() billing.Event {
			e := sold("evt_promo", "disc_ours", "coupon_disc_ours", at[0], now)
			e.Data.Object.Discounts[0].PromotionCode = "promo_1"
			return e
		}(),
		"two coupons": func() billing.Event {
			e := sold("evt_two", "disc_ours", "coupon_disc_ours", at[0], now)
			e.Data.Object.Discounts = append(e.Data.Object.Discounts, billing.SessionDiscount{Coupon: "coupon_disc_ours"})
			return e
		}(),
		"another subtotal": func() billing.Event {
			e := sold("evt_sub", "disc_ours", "coupon_disc_ours", at[0], now)
			e.Data.Object.AmountSubtotal = 2000
			return e
		}(),
		"the full price with a rate named": sold("evt_full", "disc_ours", "coupon_disc_ours", 2984, now),
	} {
		if res, err := p.Process(ctx, e); err != nil || !res.Unmapped || credits(ledger) != 0 {
			t.Fatalf("%s: %+v %v, %d left", name, res, err, credits(ledger))
		}
	}
	// The account's own rate, but on the plan only: nothing off a pack.
	planOnly := billing.NewMemoryDiscounts()
	rate(planOnly, "disc_plan", tt.ID, billing.CoversPlan, now.AddDate(0, -1, 0), now.AddDate(0, 2, 0))
	onPlan := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c1500": "credits-1500"}, lines).WithDiscounts(planOnly).WithClock(func() time.Time { return now })
	if res, err := onPlan.Process(ctx, sold("evt_plan", "disc_plan", "coupon_disc_plan", at[0], now)); err != nil || !res.Unmapped || credits(ledger) != 0 {
		t.Fatalf("the plan's only: %+v %v", res, err)
	}
	// The account's own rate, as KIFF set it: the table's credits, once.
	if res, err := p.Process(ctx, sold("evt_ok", "disc_ours", "coupon_disc_ours", at[len(at)-1], now)); err != nil || res.Action != "pack" || credits(ledger) != 1500 {
		t.Fatalf("at the rate: %+v %v, %d left", res, err, credits(ledger))
	}
	// Ended after the session was made: the price the customer was shown holds.
	if err := rates.End(ctx, "disc_ours", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if res, err := p.Process(ctx, sold("evt_ok2", "disc_ours", "coupon_disc_ours", at[0], now)); err != nil || res.Action != "pack" || credits(ledger) != 3000 {
		t.Fatalf("ended after: %+v %v, %d left", res, err, credits(ledger))
	}
	// Made after it was ended: nothing.
	if res, err := p.Process(ctx, sold("evt_after", "disc_ours", "coupon_disc_ours", at[0], now.Add(2*time.Minute))); err != nil || !res.Unmapped || credits(ledger) != 3000 {
		t.Fatalf("made after ended: %+v %v", res, err)
	}
	// No rates kept at all: a discounted session grants nothing.
	bare := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c1500": "credits-1500"}, lines).WithClock(func() time.Time { return now })
	if res, err := bare.Process(ctx, sold("evt_bare", "disc_ours", "coupon_disc_ours", at[0], now)); err != nil || !res.Unmapped || credits(ledger) != 3000 {
		t.Fatalf("no rates: %+v %v", res, err)
	}
}

// Stripe sends a session's coupon as its id, or as the coupon when expanded.
func TestSessionDiscountReadsAnIDOrAnObject(t *testing.T) {
	var ds []billing.SessionDiscount
	if err := json.Unmarshal([]byte(`[{"coupon":"co_1","promotion_code":null},{"coupon":{"id":"co_2","percent_off":10},"promotion_code":{"id":"promo_1"}}]`), &ds); err != nil {
		t.Fatal(err)
	}
	if ds[0].Coupon != "co_1" || ds[0].PromotionCode != "" || ds[1].Coupon != "co_2" || ds[1].PromotionCode != "promo_1" {
		t.Fatalf("%+v", ds)
	}
	if err := json.Unmarshal([]byte(`[{"coupon":12}]`), &ds); err == nil {
		t.Fatal("a number read as a coupon")
	}
}
