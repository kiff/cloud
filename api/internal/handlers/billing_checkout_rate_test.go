package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// brokenRates is a rate store that can't be read.
type brokenRates struct{ billing.DiscountStore }

func (brokenRates) Open(context.Context, string) (billing.Discount, bool, error) {
	return billing.Discount{}, false, errors.New("db down")
}

// Invariant: a checkout carries the account's rate only while it's in force, covers what's bought, has its coupon, and
// ops_discounts is on; a rate that can't be read opens no checkout
// Category: money
// Attack: a pack bought at a rate that ended, covers only the plan, or belongs to another account; or a checkout opened at full
// price because the rate couldn't be read
// Refused: none of those carries a discount; an unreadable rate answers 503 with no checkout
func TestBillingCheckoutCarriesTheAccountsRate(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	catalog, err := packs.ParseCatalog([]byte(`{"packs": [{"id": "credits-500", "name": "500 credits", "credits": 500, "stripe_price": "kiff_credits_500", "apple_product": "bot.tafs.credits.500"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tenants := tenant.NewMemoryStore()
	open := func(rates billing.DiscountStore, on bool, id, plan string) (int, billing.PackCheckout, billing.Checkout) {
		f := &fakeCheckout{}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithPacks(catalog, packs.NewMemory()).WithOffering(asSeeded(seededCatalog(t))).
			WithPrices(pinnedSolo, billing.PackPrices{"price_c500": "credits-500"}).WithClock(func() time.Time { return now }).
			WithRates(rates, func(context.Context) bool { return on }).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
		body := `{"pack": "credits-500"}`
		if plan != "" {
			body = `{"plan": "` + plan + `"}`
		}
		rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", body, nil)
		return rec.Code, f.pack, f.got
	}
	account := func(meta map[string]any) string {
		id := tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "s-" + id, Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	solo := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive}
	rates := billing.NewMemoryDiscounts()
	rate := func(id, covers string, starts, ends time.Time, coupon string) billing.Discount {
		d := billing.Discount{ID: billing.NewDiscountID(), TenantID: id, Rate: 20, Covers: covers, StartsAt: starts, EndsAt: ends, Why: "nonprofit", SetBy: "op"}
		if err := rates.Create(ctx, d); err != nil {
			t.Fatal(err)
		}
		if coupon != "" {
			_ = rates.SetCoupon(ctx, d.ID, coupon)
			d.CouponID = coupon
		}
		return d
	}

	// In force, covering packs: the pack's checkout carries it.
	a := account(solo)
	d := rate(a, billing.CoversBoth, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0), "co_a")
	if code, got, _ := open(rates, true, a, ""); code != http.StatusOK || got.Discount == nil || got.Discount.ID != d.ID || got.Discount.CouponID != "co_a" {
		t.Fatalf("in force: %d %+v", code, got.Discount)
	}
	// ops_discounts off: none.
	if code, got, _ := open(rates, false, a, ""); code != http.StatusOK || got.Discount != nil {
		t.Fatalf("switch off: %d %+v", code, got.Discount)
	}
	// The plan only: the pack carries none.
	b := account(solo)
	rate(b, billing.CoversPlan, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0), "co_b")
	if code, got, _ := open(rates, true, b, ""); code != http.StatusOK || got.Discount != nil {
		t.Fatalf("plan only, a pack: %d %+v", code, got.Discount)
	}
	// Past its end, or no coupon made yet: none.
	c := account(solo)
	rate(c, billing.CoversPacks, now.AddDate(0, -3, 0), now.AddDate(0, 0, -1), "co_c")
	e := account(solo)
	rate(e, billing.CoversPacks, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0), "")
	for name, id := range map[string]string{"past its end": c, "no coupon yet": e} {
		if code, got, _ := open(rates, true, id, ""); code != http.StatusOK || got.Discount != nil {
			t.Fatalf("%s: %d %+v", name, code, got.Discount)
		}
	}
	// A plan's checkout on an account with no plan yet, covering the plan: it carries it.
	n := account(nil)
	rate(n, billing.CoversPlan, now.AddDate(0, -1, 0), now.AddDate(0, 1, 0), "co_n")
	if code, _, got := open(rates, true, n, "solo"); code != http.StatusOK || got.Discount == nil || got.Discount.CouponID != "co_n" {
		t.Fatalf("a plan's checkout: %d %+v", code, got.Discount)
	}
	// Rates that can't be read: no checkout at a price nobody promised.
	if code, got, _ := open(brokenRates{}, true, a, ""); code != http.StatusServiceUnavailable || got.Pack != "" {
		t.Fatalf("unreadable: %d %+v", code, got)
	}
}
