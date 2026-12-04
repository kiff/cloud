package billing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: an account has at most one open rate, and an ended rate stays ended
// Category: money
// Attack: a second rate while one is open (two coupons stacked), or ending a rate again moving its end
// Refused: Create answers ErrDiscountOpen (the database's unique index in Postgres), End keeps the first end, and Due
// lists only open rates past their end
func TestDiscountStores(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		discountStoreContract(t, billing.NewMemoryDiscounts(), func(string) {})
	})
	t.Run("postgres", func(t *testing.T) {
		url := testdb.URL(t)
		if url == "" {
			t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping Postgres-backed test")
		}
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if err := billing.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
		tenants := tenant.NewPostgresStore(pool)
		discountStoreContract(t, &billing.PostgresDiscounts{Pool: pool}, func(id string) {
			if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "disc-" + id[len(id)-8:], Status: tenant.StatusActive}); err != nil {
				t.Fatal(err)
			}
		})
	})
}

func discountStoreContract(t *testing.T, s billing.DiscountStore, account func(id string)) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	a, b := tenant.NewID(), tenant.NewID()
	account(a)
	account(b)
	d := billing.Discount{ID: billing.NewDiscountID(), TenantID: a, Rate: 20, Covers: billing.CoversBoth, StartsAt: now, EndsAt: now.AddDate(0, 3, 0), Why: "education", SetBy: "op"}
	if err := s.Create(ctx, d); err != nil {
		t.Fatal(err)
	}
	second := d
	second.ID = billing.NewDiscountID()
	if err := s.Create(ctx, second); !errors.Is(err, billing.ErrDiscountOpen) {
		t.Fatalf("a second open rate: %v", err)
	}
	if got, ok, err := s.Open(ctx, a); err != nil || !ok || got.ID != d.ID || got.Rate != 20 || !got.EndsAt.Equal(d.EndsAt) {
		t.Fatalf("open: %+v %v %v", got, ok, err)
	}
	if _, ok, err := s.Open(ctx, b); err != nil || ok {
		t.Fatalf("another account's: %v %v", ok, err)
	}
	if err := s.SetCoupon(ctx, d.ID, "co_1"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, d.ID); err != nil || got.CouponID != "co_1" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.Get(ctx, "disc_none"); !errors.Is(err, billing.ErrDiscountNotFound) {
		t.Fatalf("no such rate: %v", err)
	}
	if err := s.End(ctx, "disc_none", now); !errors.Is(err, billing.ErrDiscountNotFound) {
		t.Fatalf("ending no such rate: %v", err)
	}
	if due, err := s.Due(ctx, now.AddDate(0, 1, 0)); err != nil || len(due) != 0 {
		t.Fatalf("not due yet: %v %v", due, err)
	}
	if due, err := s.Due(ctx, now.AddDate(0, 3, 0)); err != nil || len(due) != 1 || due[0].ID != d.ID {
		t.Fatalf("due: %v %v", due, err)
	}
	// Ended once: a second end keeps the first.
	if err := s.End(ctx, d.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.End(ctx, d.ID, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, d.ID); got.EndedAt == nil || !got.EndedAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("ended: %+v", got)
	}
	if due, _ := s.Due(ctx, now.AddDate(1, 0, 0)); len(due) != 0 {
		t.Fatalf("an ended rate is due: %v", due)
	}
	// Ended, a new one may be set; a rate that never took effect is deleted.
	if err := s.Create(ctx, second); err != nil {
		t.Fatalf("after the end: %v", err)
	}
	if err := s.Delete(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Open(ctx, a); ok {
		t.Fatal("deleted, still open")
	}
}
