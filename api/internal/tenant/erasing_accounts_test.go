package tenant_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/tenant"
)

func TestErasingAccountsReadsTheTenantsState(t *testing.T) {
	ctx := context.Background()
	s := tenant.NewMemoryStore()
	for _, slug := range []string{"live", "pending", "gone"} {
		if err := s.Create(ctx, sampleTenant(slug)); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]string{}
	all, err := s.List(ctx, tenant.ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range all {
		ids[tt.Slug] = tt.ID
	}
	_ = s.SetStatus(ctx, ids["live"], tenant.StatusActive, nil)
	_ = s.SetStatus(ctx, ids["pending"], tenant.StatusDeletedPending, nil)
	_ = s.SetStatus(ctx, ids["gone"], tenant.StatusDeleted, nil)
	e := tenant.ErasingAccounts{Store: s}
	for slug, want := range map[string]bool{"live": false, "pending": true, "gone": true} {
		got, err := e.Erasing(ctx, ids[slug])
		if err != nil || got != want {
			t.Fatalf("%s: %v %v, want %v", slug, got, err, want)
		}
	}
	// An account the store doesn't know counts as gone: nothing to sign in to.
	if got, err := e.Erasing(ctx, "no-such-tenant"); err != nil || !got {
		t.Fatalf("unknown: %v %v", got, err)
	}
}
