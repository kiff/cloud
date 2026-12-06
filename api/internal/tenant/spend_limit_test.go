package tenant_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/tenant"
)

// raiseRecord is a raise's record from from to to.
func raiseRecord(from, to int64) tenant.BillingChange {
	now := time.Now().UTC().Truncate(time.Microsecond)
	return tenant.BillingChange{At: now, By: "user_ana", Via: "Ana's iPhone", Kind: tenant.BillingChangeSpendLimit,
		From: from, To: to, PeriodStart: now.AddDate(0, 0, -3), BeyondCents: 1250}
}

// The spend limit is raised only from the limit it is, so raises at once
// from the same limit add one step; an account with none raises from the
// unset value. Each raise that applies is recorded with it, and one that
// doesn't leaves no record. Run on both stores.
func testRaiseSpendLimit(t *testing.T, store tenant.Store) {
	t.Helper()
	ctx := context.Background()
	tt := tenant.Tenant{ID: tenant.NewID(), Slug: "limit-" + tenant.NewID()[4:12], Status: tenant.StatusActive}
	if err := store.Create(ctx, tt); err != nil {
		t.Fatal(err)
	}
	if err := store.RaiseSpendLimit(ctx, tt.ID, 200, 300, 100, raiseRecord(200, 300)); !errors.Is(err, tenant.ErrLimitChanged) {
		t.Fatalf("from a limit it isn't: %v", err)
	}
	if err := store.RaiseSpendLimit(ctx, tt.ID, 100, 200, 100, tenant.BillingChange{}); !errors.Is(err, tenant.ErrNoBillingChange) {
		t.Fatalf("without its record: %v", err)
	}
	if got, _ := store.Get(ctx, tt.ID); tenant.SpendLimitCents(got) != 0 {
		t.Fatalf("a raise without its record changed the limit: %d", tenant.SpendLimitCents(got))
	}
	if cs, err := store.BillingChanges(ctx, tt.ID, 0); err != nil || len(cs) != 0 {
		t.Fatalf("records before any raise applied: %v %v", cs, err)
	}
	if err := store.RaiseSpendLimit(ctx, tt.ID, 100, 200, 100, raiseRecord(100, 200)); err != nil {
		t.Fatalf("from the unset value: %v", err)
	}
	got, _ := store.Get(ctx, tt.ID)
	if tenant.SpendLimitCents(got) != 200 {
		t.Fatalf("the limit: %d", tenant.SpendLimitCents(got))
	}
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch err := store.RaiseSpendLimit(ctx, tt.ID, 200, 300, 100, raiseRecord(200, 300)); {
			case err == nil:
				ok.Add(1)
			case !errors.Is(err, tenant.ErrLimitChanged):
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, _ = store.Get(ctx, tt.ID)
	if ok.Load() != 1 || tenant.SpendLimitCents(got) != 300 {
		t.Fatalf("8 at once: %d applied, limit %d", ok.Load(), tenant.SpendLimitCents(got))
	}
	if err := store.RaiseSpendLimit(ctx, tenant.NewID(), 100, 200, 100, raiseRecord(100, 200)); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("an unknown account: %v", err)
	}
	cs, err := store.BillingChanges(ctx, tt.ID, 0)
	if err != nil || len(cs) != 2 {
		t.Fatalf("one record a raise that applied: %v %v", cs, err)
	}
	if cs[0].From != 200 || cs[0].To != 300 || cs[1].From != 100 || cs[1].To != 200 {
		t.Fatalf("newest first: %+v", cs)
	}
	want := raiseRecord(100, 200)
	c := cs[1]
	if c.Tenant != tt.ID || !strings.HasPrefix(c.ID, "bch_") || c.By != want.By || c.Via != want.Via || c.Kind != want.Kind ||
		c.BeyondCents != 1250 || c.PeriodStart.IsZero() || !c.PeriodStart.Before(c.At) {
		t.Fatalf("the record: %+v", c)
	}

	// The voice setting, with its record; without one it isn't set. A turn
	// to where it already is changes and records nothing.
	on := tenant.BillingChange{At: time.Now(), By: "user_ben", PeriodStart: time.Now()}
	if _, err := store.TurnVoiceIntoLimit(ctx, tt.ID, true, tenant.BillingChange{}); !errors.Is(err, tenant.ErrNoBillingChange) {
		t.Fatalf("the voice setting without its record: %v", err)
	}
	if got, _ := store.Get(ctx, tt.ID); tenant.VoiceIntoLimitOf(got).On {
		t.Fatal("the voice setting was set without its record")
	}
	if changed, err := store.TurnVoiceIntoLimit(ctx, tt.ID, true, on); err != nil || !changed {
		t.Fatalf("turning it on: %v %v", changed, err)
	}
	if got, _ := store.Get(ctx, tt.ID); !tenant.VoiceIntoLimitOf(got).On {
		t.Fatal("the voice setting isn't on")
	}
	if cs, _ := store.BillingChanges(ctx, tt.ID, 0); len(cs) != 3 || cs[0].Kind != tenant.BillingChangeVoiceIntoLimit || cs[0].By != "user_ben" || cs[0].Via != "" || cs[0].From != 0 || cs[0].To != 1 {
		t.Fatalf("the voice setting's record: %+v", cs)
	}
	if changed, err := store.TurnVoiceIntoLimit(ctx, tt.ID, true, on); err != nil || changed {
		t.Fatalf("turning it on again: %v %v", changed, err)
	}
	if cs, _ := store.BillingChanges(ctx, tt.ID, 0); len(cs) != 3 {
		t.Fatalf("a turn to where it was was recorded: %+v", cs)
	}
	if changed, err := store.TurnVoiceIntoLimit(ctx, tt.ID, false, on); err != nil || !changed {
		t.Fatalf("turning it off: %v %v", changed, err)
	}
	if cs, _ := store.BillingChanges(ctx, tt.ID, 0); len(cs) != 4 || cs[0].From != 1 || cs[0].To != 0 {
		t.Fatalf("turning it off's record: %+v", cs)
	}
	if _, err := store.TurnVoiceIntoLimit(ctx, tenant.NewID(), true, on); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("an unknown account's setting: %v", err)
	}
	if cs, _ := store.BillingChanges(ctx, tt.ID, 1); len(cs) != 1 {
		t.Fatalf("a limit of 1: %d", len(cs))
	}
}

// A warning is marked once a period at each share: again at the same or a
// lower share is false, a higher one or a new period true. Run on both
// stores.
func testMarkCreditsWarned(t *testing.T, store tenant.Store) {
	t.Helper()
	ctx := context.Background()
	tt := tenant.Tenant{ID: tenant.NewID(), Slug: "warned-" + tenant.NewID()[4:12], Status: tenant.StatusActive}
	if err := store.Create(ctx, tt); err != nil {
		t.Fatal(err)
	}
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, c := range []struct {
		period time.Time
		pct    int
		want   bool
	}{
		{nov, 80, true}, {nov, 80, false}, {nov, 100, true}, {nov, 80, false}, {nov, 100, false},
		{nov.AddDate(0, 1, 0), 80, true},
	} {
		if first, err := store.MarkCreditsWarned(ctx, tt.ID, c.period, c.pct); err != nil || first != c.want {
			t.Fatalf("mark %d (%s at %d): %v %v, want %v", i, c.period.Format("Jan"), c.pct, first, err, c.want)
		}
	}
	var firsts atomic.Int32
	var wg sync.WaitGroup
	dec := nov.AddDate(0, 2, 0)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if first, err := store.MarkCreditsWarned(ctx, tt.ID, dec, 80); err != nil {
				t.Error(err)
			} else if first {
				firsts.Add(1)
			}
		}()
	}
	wg.Wait()
	if firsts.Load() != 1 {
		t.Fatalf("8 at once: %d firsts", firsts.Load())
	}
	if _, err := store.MarkCreditsWarned(ctx, tenant.NewID(), nov, 80); !errors.Is(err, tenant.ErrNotFound) {
		t.Fatalf("an unknown account: %v", err)
	}
}

func TestMemoryStoreSpendLimitAndWarnings(t *testing.T) {
	t.Parallel()
	testRaiseSpendLimit(t, tenant.NewMemoryStore())
	testMarkCreditsWarned(t, tenant.NewMemoryStore())
}

func TestPostgresStoreSpendLimitAndWarnings(t *testing.T) {
	pool := requirePostgres(t)
	truncateTenants(t, pool)
	defer truncateTenants(t, pool)
	testRaiseSpendLimit(t, tenant.NewPostgresStore(pool))
	testMarkCreditsWarned(t, tenant.NewPostgresStore(pool))
}
