package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// With purchases on, a purchase schema that fails fails the boot, as every
// other store's does: an API that starts anyway serves no issuer
// authorization, no money event and no owner exception, with one log line to
// say so. Off, or without a database, nothing is applied.
func TestAPurchaseSchemaThatFailsFailsTheBootWhenPurchasesAreOn(t *testing.T) {
	ctx := context.Background()
	// pgxpool connects on first use, so this pool never reaches a database.
	pool, err := pgxpool.New(ctx, "postgres://kiff@127.0.0.1:1/kiff")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	on := env(map[string]string{envPurchases: "on", envPurchaseTenants: "t_test"})
	off := env(map[string]string{})
	broken := errors.New("relation purchase.cases: permission denied")

	applied := 0
	apply := func(err error) func(context.Context, *pgxpool.Pool) error {
		return func(context.Context, *pgxpool.Pool) error { applied++; return err }
	}

	wired, err := applyPurchaseSchema(ctx, pool, on, apply(broken))
	if err == nil || wired {
		t.Fatalf("on, schema failed: wired=%v err=%v; want the boot's error", wired, err)
	}
	if !errors.Is(err, broken) || !strings.HasPrefix(err.Error(), "apply purchases: ") {
		t.Fatalf("on, schema failed: the error is %q", err)
	}

	if wired, err := applyPurchaseSchema(ctx, pool, on, apply(nil)); err != nil || !wired {
		t.Fatalf("on, schema applied: wired=%v err=%v", wired, err)
	}

	applied = 0
	if wired, err := applyPurchaseSchema(ctx, pool, off, apply(broken)); err != nil || wired || applied != 0 {
		t.Fatalf("off: wired=%v err=%v, applied %d times; want nothing applied", wired, err, applied)
	}
	// On in name only: a test phase that names no account is off, as purchasesOn says.
	if wired, err := applyPurchaseSchema(ctx, pool, env(map[string]string{envPurchases: "on"}), apply(broken)); err != nil || wired || applied != 0 {
		t.Fatalf("on, no account named: wired=%v err=%v, applied %d times; want nothing applied", wired, err, applied)
	}
	if wired, err := applyPurchaseSchema(ctx, nil, on, apply(broken)); err != nil || wired || applied != 0 {
		t.Fatalf("on, no database: wired=%v err=%v, applied %d times; want nothing applied", wired, err, applied)
	}
}

// The schema is applied once, at boot: newRouter no longer applies it, and
// wires purchases only when the boot did.
func TestTheRouterWiresPurchasesOnlyAfterTheBootAppliedTheirSchema(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	router := src[strings.Index(src, "func newRouter("):]
	router = router[:strings.Index(router, "\n}\n")]
	if strings.Contains(router, "purchase.ApplySchema") {
		t.Fatal("newRouter still applies the purchase schema, where a failure can't fail the boot")
	}
	if !strings.Contains(router, "if on && deps.pool != nil && deps.purchaseSchema {") {
		t.Fatal("newRouter wires purchases without the boot's applied schema")
	}
	if !strings.Contains(src, "purchaseSchema, err := applyPurchaseSchema(ctx, pool, os.Getenv, purchase.ApplySchema)") {
		t.Fatal("the boot doesn't apply the purchase schema")
	}
}
