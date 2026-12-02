package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/playstore"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Invariant: each store's test grants are on only when its switch reads exactly "on"; unset, empty, "off" or any other
// spelling leaves them off, and a test Solo on an unlisted fresh account is refused
// Category: money
// Attack: KIFF_GOOGLE_SANDBOX_ANY (or KIFF_APPLE_SANDBOX_ANY) is the way to turn free test Solos off overnight; a build that
// ignores it, or reads "ON " as on, keeps handing them out
// Refused: only "on" (spaces aside) wires the grants; every other value gives ErrSandbox
func TestEachStoresSandboxAnySwitchTurnsItsTestGrantsOnOnlyWhenOn(t *testing.T) {
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	stores := []struct {
		store          appstore.Store
		tenants, swtch string
	}{
		{appstore.AppStore(catalog), envAppleSandboxTenants, envAppleSandboxAny},
		{playstore.GooglePlay(catalog), envGoogleTestTenants, envGoogleSandboxAny},
	}
	values := map[string]*string{"unset": nil, "empty": ptr(""), "off": ptr("off"), "ON with a space": ptr("ON "), "true": ptr("true"),
		"on": ptr("on"), "on with spaces": ptr(" on ")}
	for _, s := range stores {
		for name, v := range values {
			t.Run(s.store.Name+"/"+name, func(t *testing.T) {
				ctx := context.Background()
				t.Setenv(s.tenants, "")
				t.Setenv(s.swtch, "")
				if v == nil {
					os.Unsetenv(s.swtch)
				} else {
					t.Setenv(s.swtch, *v)
				}
				tenants, accounts, ledger := tenant.NewMemoryStore(), appstore.NewMemoryAccounts(), packs.NewMemory()
				p := storeProcessor(s.store, s.tenants, s.swtch, storeDeps{tenants: tenants, accounts: accounts, ledger: ledger, credits: ledger,
					catalog: catalog, seen: billing.NewMemoryStore(), testGrants: &appstore.MemoryTestGrants{},
					logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
				id := tenant.NewID()
				if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "a-" + id[len(id)-10:], Status: tenant.StatusActive,
					Metadata: map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)}}); err != nil {
					t.Fatal(err)
				}
				token, err := accounts.Token(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Now()
				res, err := p.PurchasedAs(ctx, appstore.DidRenew, appstore.Transaction{TransactionID: "t-1", OriginalTransactionID: "t-1",
					ProductID: s.store.SoloProduct, Type: appstore.TypeSubscription, PurchaseDate: now.UnixMilli(),
					ExpiresDate: now.Add(time.Hour).UnixMilli(), AppAccountToken: token, Environment: appstore.EnvSandbox, Quantity: 1},
					appstore.Caller{TenantID: id})
				on := name == "on" || name == "on with spaces"
				switch {
				case on && (err != nil || res.Action != "solo_test"):
					t.Fatalf("switch on: %+v %v", res, err)
				case !on && !errors.Is(err, appstore.ErrSandbox):
					t.Fatalf("switch %s: %+v %v, want ErrSandbox", name, res, err)
				}
				got, _ := tenants.Get(ctx, id)
				if _, granted := tenant.StoreTestUntil(got); granted != on {
					t.Fatalf("switch %s: granted %v", name, granted)
				}
			})
		}
	}
}

func ptr(s string) *string { return &s }
