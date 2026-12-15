package purchase

import (
	"context"
	"testing"
)

// The platform's own test account (PlatformAccount) serves every test tenant
// recorded on it: an issuer event on it names its tenant by the card's case,
// never by the account (IssuerDeclined, the capture path), so several test
// tenants may share it. A real connected account stays one tenant's.
// Plant: put back the plain UNIQUE (account), and the second test tenant
// isn't recorded.
func TestThePlatformTestAccountServesSeveralTestTenants(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for _, tenant := range []string{"t_tafs_test", "t_desk_test"} {
		if err := s.SetAccount(ctx, tenant, PlatformAccount); err != nil {
			t.Fatalf("%s on the platform test account: %v", tenant, err)
		}
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM purchase.accounts WHERE account = $1`, PlatformAccount).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("tenants on the platform test account: %d, want 2", n)
	}
	// testStore recorded t_acme on acct_acme: a second tenant on that real account is refused.
	if err := s.SetAccount(ctx, "t_other", "acct_acme"); err == nil {
		t.Fatal("a second tenant was recorded on a real connected account")
	}
}

// A database made before the platform account could be shared still has the
// plain unique key; the schema takes it out, and the one-tenant rule stays
// for every real account.
func TestTheSchemaLiftsTheOldUniqueKeyOnAnExistingTable(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	if _, err := s.Pool.Exec(ctx, `ALTER TABLE purchase.accounts DROP CONSTRAINT IF EXISTS accounts_account_key`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `ALTER TABLE purchase.accounts ADD CONSTRAINT accounts_account_key UNIQUE (account)`); err != nil {
		t.Fatal(err)
	}
	// As a database last migrated by the schema before this one: its text isn't the one recorded, so it runs.
	if _, err := s.Pool.Exec(ctx, `DELETE FROM cloud_meta.schemas_applied WHERE name = 'purchase/purchase'`); err != nil {
		t.Fatal(err)
	}
	if err := ApplySchema(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAccount(ctx, "t_one", PlatformAccount); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAccount(ctx, "t_two", PlatformAccount); err != nil {
		t.Fatalf("the old unique key is still there: %v", err)
	}
	if err := s.SetAccount(ctx, "t_three", "acct_acme"); err == nil {
		t.Fatal("a second tenant was recorded on a real connected account")
	}
}
