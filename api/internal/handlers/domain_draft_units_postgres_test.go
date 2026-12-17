package handlers_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: a template draft's currency is read from its own account's money tools alone
// Category: money
// Attack: another account's connected money tool names the currency of this account's drafted domain, so its amounts count in a unit the person never connected
// Refused: each account reads only its own tools' (amount_unit, amount_scale); an account with none reads none
func TestATemplateDraftReadsOnlyItsOwnAccountsCurrency(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	drop := func() { _, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS gateway CASCADE`) }
	drop()
	t.Cleanup(drop)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA gateway;
		CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL, amount_arg text NOT NULL DEFAULT '', amount_unit text NOT NULL DEFAULT '', amount_scale int NOT NULL DEFAULT 0);
		INSERT INTO gateway.tools VALUES
			('acct-eur', 'refund', 'amount', 'EUR', 2),
			('acct-eur', 'lookup', '', '', 0),
			('acct-usd', 'refund', 'amount', 'USD', 2),
			('acct-none', 'lookup', '', 'GBP', 2)`); err != nil {
		t.Fatal(err)
	}
	read := handlers.PostgresAccountUnits(pool)
	for tenant, want := range map[string][]handlers.AccountUnit{
		"acct-eur":  {{Unit: "EUR", Scale: 2}},
		"acct-usd":  {{Unit: "USD", Scale: 2}},
		"acct-none": nil,
		"acct-new":  nil,
	} {
		got, err := read(ctx, tenant)
		if err != nil {
			t.Fatalf("%s: %v", tenant, err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: read %v, want %v", tenant, got, want)
		}
	}
}
