package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: a rate ends on its date: audited, off the subscription, its coupon deleted, recorded ended at its date
// Category: money
// Attack: a rate keeps discounting invoices or checkouts after the date it was set for (Stripe counts months, not the date)
// Refused: the sweep ends every rate due; one Stripe refuses stays open and is tried again, the others still end
func TestRateSweepEndsRatesOnTheirDate(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2027, 3, 5, 10, 0, 0, 0, time.UTC)
	tenants := tenant.NewMemoryStore()
	mk := func(sub string) string {
		id := tenant.NewID()
		_ = tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "s-" + id, Status: tenant.StatusActive})
		if sub != "" {
			_ = tenants.SetMetadata(ctx, id, billing.MetaStripeSubscriptionID, sub)
		}
		return id
	}
	rates := billing.NewMemoryDiscounts()
	rate := func(id, covers string, ends time.Time) billing.Discount {
		d := billing.Discount{ID: billing.NewDiscountID(), TenantID: id, Rate: 20, Covers: covers, StartsAt: now.AddDate(0, -3, 0), EndsAt: ends, Why: "nonprofit", SetBy: "op"}
		_ = rates.Create(ctx, d)
		_ = rates.SetCoupon(ctx, d.ID, "co_"+d.ID)
		d.CouponID = "co_" + d.ID
		return d
	}
	due := rate(mk("sub_due"), billing.CoversBoth, now.Add(-time.Hour))
	packsOnly := rate(mk(""), billing.CoversPacks, now.Add(-time.Minute))
	later := rate(mk("sub_later"), billing.CoversBoth, now.AddDate(0, 1, 0))
	f := &fakeRateStripe{fail: map[string]error{}}
	audit := operatoraudit.NewMemoryStore()
	s := RateSweep{Rates: rates, Stripe: f, Tenants: tenants, Audit: audit, Now: func() time.Time { return now }}

	n, err := s.Sweep(ctx)
	if err != nil || n != 2 {
		t.Fatalf("swept %d, %v", n, err)
	}
	for _, d := range []billing.Discount{due, packsOnly} {
		got, _ := rates.Get(ctx, d.ID)
		if got.EndedAt == nil || !got.EndedAt.Equal(d.EndsAt) {
			t.Fatalf("%s not ended at its date: %+v", d.ID, got)
		}
	}
	if got, _ := rates.Get(ctx, later.ID); got.EndedAt != nil {
		t.Fatal("a rate not due was ended")
	}
	calls := strings.Join(f.calls, "|")
	if !strings.Contains(calls, "remove sub_due co_"+due.ID) || !strings.Contains(calls, "delete co_"+due.ID) || !strings.Contains(calls, "delete co_"+packsOnly.ID) ||
		strings.Contains(calls, later.ID) || strings.Count(calls, "remove") != 1 {
		t.Fatalf("Stripe: %v", f.calls)
	}
	entries, _ := audit.List(ctx, due.TenantID, 10)
	if len(entries) != 1 || entries[0].Action != operatoraudit.ActionDiscountEnd || entries[0].OperatorSubject != RateSweepSubject {
		t.Fatalf("audit: %+v", entries)
	}

	// Stripe refuses one: it stays open for the next sweep.
	stuck := rate(mk("sub_stuck"), billing.CoversPlan, now.Add(-time.Minute))
	f.fail["remove"] = errors.New("stripe down")
	if n, err := s.Sweep(ctx); err == nil || n != 0 {
		t.Fatalf("refused: %d %v", n, err)
	}
	if got, _ := rates.Get(ctx, stuck.ID); got.EndedAt != nil {
		t.Fatal("ended though Stripe refused")
	}
	f.fail = map[string]error{}
	if n, err := s.Sweep(ctx); err != nil || n != 1 {
		t.Fatalf("next sweep: %d %v", n, err)
	}
}
