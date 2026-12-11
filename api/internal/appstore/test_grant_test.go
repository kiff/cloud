package appstore_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/appstore/appstoretest"
	"github.com/kiff/cloud/api/internal/operatoralerts"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// testRig is the rig with test grants on, the credits ledger read for packs
// bought, and the operators' alerts heard.
func testRig(t *testing.T) (*rig, *appstore.MemoryTestGrants, *operatoralerts.MemoryStore) {
	r := newRig(t)
	grants, alerts := &appstore.MemoryTestGrants{}, operatoralerts.NewMemoryStore()
	r.p.WithCredits(r.ledger).WithTestGrants(grants, alerts)
	return r, grants, alerts
}

func sandboxSolo(t *testing.T, r *rig, id, orig, token string, expires time.Time) appstore.Transaction {
	m := txn(id, r.catalog.Solo.AppleProduct, token, now, expires)
	m["originalTransactionId"], m["environment"] = orig, appstore.EnvSandbox
	return decoded(t, m)
}

// Invariant: App Review's own fresh account sees the Solo it bought in Apple's Sandbox, bounded, and nobody else gets anything free
// Category: money
// Attack: 1 Dec, a reviewer signed up and bought Solo in the sandbox; KIFF refused it as a test purchase on an unlisted account, and
// the build was rejected ("the plan did not reflect"). Opening the sandbox wide would hand TestFlight testers a free plan
// Refused: a Sandbox Solo on an account that never paid is a test Solo, once per account and per subscription, for 24 h to 7 days,
// at most 10 a day; a pack, a second subscription, an account with money on it, and the switch off are refused as before
func TestASandboxSoloOnAFreshAccountIsABoundedTestSolo(t *testing.T) {
	ctx := context.Background()
	r, grants, _ := testRig(t)
	fresh, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	// Apple's sandbox "month" is minutes: the grant runs at least a day.
	res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-1", "orig-review", token, now.Add(5*time.Minute)), appstore.Caller{TenantID: fresh})
	if err != nil || res.Action != "solo_test" {
		t.Fatalf("the reviewer's Solo: %+v %v", res, err)
	}
	until := now.Add(appstore.TestGrantMinHours * time.Hour).Format(time.RFC3339)
	for k, want := range map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyStoreTestUntil: until, tenant.MetadataKeyBillingSource: "apple",
		tenant.MetadataKeyPeriodEnd: until, appstore.MetaExpiresAt: until} {
		if got := r.meta(t, fresh, k); got != want {
			t.Errorf("%s: %v, want %v", k, got, want)
		}
	}
	// Its renewal (the same subscription) changes nothing; another subscription on the account gets nothing more.
	if res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-2", "orig-review", token, now.Add(10*time.Minute)), appstore.Caller{TenantID: fresh}); err != nil || !res.Duplicate {
		t.Fatalf("the same subscription again: %+v %v", res, err)
	}
	if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-3", "orig-other", token, now.Add(time.Hour)), appstore.Caller{TenantID: fresh}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a second subscription on the account: %v", err)
	}
	if got := r.meta(t, fresh, tenant.MetadataKeyStoreTestUntil); got != until {
		t.Fatalf("the grant moved: %v", got)
	}
	// A sandbox pack credits nothing, on a granted account or any other.
	if _, err := r.p.Purchased(ctx, func() appstore.Transaction {
		m := txn("s-4", "bot.tafs.credits.500", token, now, time.Time{})
		m["environment"] = appstore.EnvSandbox
		return decoded(t, m)
	}(), appstore.Caller{TenantID: fresh}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a sandbox pack: %v", err)
	}
	// Nor on an account that never had a grant: a sandbox pack is never a test grant, and nothing is written.
	packOnly, packToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	pack := txn("s-6", "bot.tafs.credits.1500", packToken, now, time.Time{})
	pack["originalTransactionId"], pack["environment"] = "orig-pack", appstore.EnvSandbox
	if _, err := r.p.Purchased(ctx, decoded(t, pack), appstore.Caller{TenantID: packOnly}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a sandbox pack on a fresh account: %v", err)
	}
	if _, ok, _ := grants.Of(ctx, packOnly); ok || r.meta(t, packOnly, tenant.MetadataKeyStoreTestUntil) != nil {
		t.Fatal("a sandbox pack made a test grant")
	}
	// The subscription can't be granted again on another account.
	other, otherToken := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-5", "orig-review", otherToken, now.Add(time.Hour)), appstore.Caller{TenantID: other}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("the same subscription on another account: %v", err)
	}
	if g, ok, _ := grants.Of(ctx, fresh); !ok || g.OriginalTransaction != "orig-review" {
		t.Fatalf("the grant kept: %+v %v", g, ok)
	}
}

// An account with money on it, ever, never takes a test grant: a plan billed by anyone, a plan beyond the trial, or a pack bought.
func TestATestGrantNeverLandsOnAnAccountWithMoneyOnIt(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	for name, meta := range map[string]map[string]any{
		"billed on kiff.dev":  {tenant.MetadataKeyPlan: string(tenant.PlanTrial), tenant.MetadataKeyBillingSource: "stripe"},
		"on Solo with Google": {tenant.MetadataKeyPlan: string(tenant.PlanSolo), tenant.MetadataKeyBillingSource: "google"},
		"on Company":          {tenant.MetadataKeyPlan: string(tenant.PlanCompany)},
	} {
		id, token := r.account(t, meta)
		if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-"+id, "orig-"+id, token, now.Add(time.Hour)), appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrSandbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bought, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, _, err := r.ledger.RecordCredits(ctx, packs.CreditGrant{TenantID: bought, Pack: "credits-500", Credits: 500, Kind: packs.KindBought,
		Source: packs.SourceApple, SourceTxn: "real-1", At: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-bought", "orig-bought", token, now.Add(time.Hour)), appstore.Caller{TenantID: bought}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("an account that bought a pack: %v", err)
	}
	// With the switch off (no test grants), a fresh account's sandbox Solo is refused, as before.
	off := newRig(t)
	id, tok := off.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, err := off.p.Purchased(ctx, sandboxSolo(t, off, "s-off", "orig-off", tok, now.Add(time.Hour)), appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("test grants off: %v", err)
	}
	// Another account's appAccountToken is refused before anything else.
	a, _ := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	_, bTok := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-x", "orig-x", bTok, now.Add(time.Hour)), appstore.Caller{TenantID: a}); !errors.Is(err, appstore.ErrNotYours) {
		t.Fatalf("another account's token: %v", err)
	}
}

// At most TestGrantsPerDay grants a UTC day, and the operators hear of them from TestGrantsAlertAt.
func TestTestGrantsAreCappedADayAndAlerted(t *testing.T) {
	ctx := context.Background()
	r, _, alerts := testRig(t)
	for i := range appstore.TestGrantsPerDay + 1 {
		id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
		_, err := r.p.Purchased(ctx, sandboxSolo(t, r, fmt.Sprintf("s-%d", i), fmt.Sprintf("orig-%d", i), token, now.Add(time.Hour)), appstore.Caller{TenantID: id})
		if i < appstore.TestGrantsPerDay && err != nil {
			t.Fatalf("grant %d: %v", i+1, err)
		}
		if i == appstore.TestGrantsPerDay && !errors.Is(err, appstore.ErrSandbox) {
			t.Fatalf("grant %d of the day: %v", i+1, err)
		}
		if i+1 == appstore.TestGrantsAlertAt-1 {
			if list, _ := alerts.List(ctx, true, 10); len(list) != 0 {
				t.Fatalf("an alert before %d: %+v", appstore.TestGrantsAlertAt, list)
			}
		}
	}
	list, _ := alerts.List(ctx, true, 10)
	if len(list) != 1 || list[0].Kind != appstore.AlertKindTestGrants || list[0].Count < 2 {
		t.Fatalf("the operators' alert: %+v", list)
	}
}

// The grant runs Apple's expiry, at least a day and at most TestGrantDays.
func TestATestGrantRunsADayToAWeek(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct{ expires, want time.Time }{
		"a sandbox month (minutes)": {now.Add(5 * time.Minute), now.Add(24 * time.Hour)},
		"three days":                {now.Add(72 * time.Hour), now.Add(72 * time.Hour)},
		"a year":                    {now.AddDate(1, 0, 0), now.AddDate(0, 0, appstore.TestGrantDays)},
	} {
		r, _, _ := testRig(t)
		id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
		if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-"+id, "orig-"+id, token, c.expires), appstore.Caller{TenantID: id}); err != nil {
			t.Fatal(err)
		}
		if got := r.meta(t, id, tenant.MetadataKeyStoreTestUntil); got != c.want.Format(time.RFC3339) {
			t.Errorf("%s: until %v, want %v", name, got, c.want)
		}
	}
}

// Only Production and Sandbox payloads are taken: Xcode's local StoreKit testing and anything else are refused.
func TestOnlyProductionAndSandboxPayloadsAreTaken(t *testing.T) {
	s := appstoretest.New(t)
	v := appstore.NewTestVerifier(s.Root, bundle, []string{"Production", "Sandbox"}, func() time.Time { return now })
	for _, env := range []string{"Xcode", "LocalTesting", ""} {
		m := txn("x-"+env, "bot.tafs.solo.monthly", "tok", now, now.Add(time.Hour))
		m["environment"] = env
		if _, err := v.DecodeTransaction(s.Sign(t, m)); !errors.Is(err, appstore.ErrInvalid) {
			t.Errorf("environment %q: %v", env, err)
		}
	}
}

// The Postgres store holds the bounds under concurrent grants: one per account, one per subscription, and the day's cap.
func TestPostgresTestGrantsHoldTheirBounds(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ids := make([]string, 6)
	for i := range ids {
		ids[i] = fmt.Sprintf("tg-acct-%d", i)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS cloud_meta; CREATE TABLE IF NOT EXISTS cloud_meta.tenants (id text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := appstore.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM cloud_meta.apple_test_grants WHERE tenant_id LIKE 'tg-acct-%'`); err != nil {
		t.Fatal(err)
	}
	s := appstore.NewPostgresTestGrants(pool)
	day := time.Date(2031, 1, 2, 10, 0, 0, 0, time.UTC) // a day no other test grants on
	g := func(i int, orig string) appstore.TestGrant {
		return appstore.TestGrant{TenantID: ids[i], OriginalTransaction: orig, Product: "p", GrantedAt: day, Until: day.Add(24 * time.Hour)}
	}
	if ok, today, err := s.Grant(ctx, g(0, "tg-o-0"), 3); err != nil || !ok || today != 1 {
		t.Fatalf("the first: %v %d %v", ok, today, err)
	}
	if ok, _, _ := s.Grant(ctx, g(0, "tg-o-0b"), 3); ok {
		t.Fatal("a second grant on one account")
	}
	if ok, _, _ := s.Grant(ctx, g(1, "tg-o-0"), 3); ok {
		t.Fatal("one subscription granted on two accounts")
	}
	// The cap, under concurrent grants: exactly 3 that day.
	var wg sync.WaitGroup
	for i := 1; i < len(ids); i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); _, _, _ = s.Grant(ctx, g(i, fmt.Sprintf("tg-o-%d", i)), 3) }(i)
	}
	wg.Wait()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.apple_test_grants WHERE tenant_id LIKE 'tg-acct-%'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("grants that day: %d %v", n, err)
	}
	if got, ok, err := s.Of(ctx, ids[0]); err != nil || !ok || got.OriginalTransaction != "tg-o-0" {
		t.Fatalf("the account's grant: %+v %v %v", got, ok, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM cloud_meta.apple_test_grants WHERE tenant_id LIKE 'tg-acct-%'`); err != nil {
		t.Fatal(err)
	}
}

// Invariant: real money on an account that had a test grant applies as on any account, and the grant is gone
// Category: money
// Attack: a TestFlight tester's account had a test grant; they then buy Solo from the App Store build with the same
// account. The sandbox subscription read as a second subscription (refused, after Apple charged), or the ended marker
// kept a paid Solo reading as the trial
// Refused: nothing refused: a Production purchase ends the test grant first, then applies as usual
func TestRealMoneyAfterATestGrantAppliesAndEndsIt(t *testing.T) {
	ctx := context.Background()
	prodSolo := func(r *rig, id, orig, token string) appstore.Transaction {
		m := txn(id, r.catalog.Solo.AppleProduct, token, now, now.AddDate(0, 1, 0))
		m["originalTransactionId"] = orig
		return decoded(t, m)
	}
	granted := func(r *rig) (string, string) {
		id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
		if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-"+id, "orig-sb-"+id, token, now.Add(time.Hour)), appstore.Caller{TenantID: id}); err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	check := func(name string, r *rig, id, orig string) {
		got, _ := r.tenants.Get(ctx, id)
		if tenant.PlanFor(got).Canonical != tenant.PlanSolo || tenant.BillingSourceOf(got) != tenant.BillingApple ||
			r.meta(t, id, tenant.MetadataKeyStoreTestUntil) != "" || r.meta(t, id, appstore.MetaOriginalTransaction) != orig {
			t.Errorf("%s: plan %s, billing %s, marker %v, subscription %v", name, tenant.PlanFor(got).Canonical, tenant.BillingSourceOf(got),
				r.meta(t, id, tenant.MetadataKeyStoreTestUntil), r.meta(t, id, appstore.MetaOriginalTransaction))
		}
	}
	// (a) Inside the grant.
	r, _, _ := testRig(t)
	id, token := granted(r)
	if err := r.tenants.SetMetadata(ctx, id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if res, err := r.p.Purchased(ctx, prodSolo(r, "p-1", "orig-prod-1", token), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("a real Solo inside the grant: %+v %v", res, err)
	}
	check("inside the grant", r, id, "orig-prod-1")
	// (b) After it ended.
	r, _, _ = testRig(t)
	id, token = granted(r)
	if err := r.tenants.SetMetadata(ctx, id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(-time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if res, err := r.p.Purchased(ctx, prodSolo(r, "p-2", "orig-prod-2", token), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo" {
		t.Fatalf("a real Solo after the grant: %+v %v", res, err)
	}
	check("after the grant", r, id, "orig-prod-2")
	// (c) A real pack: credited as bought, and the grant is gone.
	r, _, _ = testRig(t)
	id, token = granted(r)
	if res, err := r.p.Purchased(ctx, decoded(t, txn("p-3", "bot.tafs.credits.500", token, now, time.Time{})), appstore.Caller{TenantID: id}); err != nil || res.Action != "pack" {
		t.Fatalf("a real pack after the grant: %+v %v", res, err)
	}
	if bought, _ := r.ledger.BoughtPacks(ctx, id); len(bought) != 1 || r.meta(t, id, tenant.MetadataKeyStoreTestUntil) != "" ||
		r.meta(t, id, appstore.MetaOriginalTransaction) != "" || r.meta(t, id, tenant.MetadataKeyPlan) != string(tenant.PlanTrial) {
		t.Fatalf("the pack: bought %v, marker %v, sandbox subscription %v, plan %v", bought, r.meta(t, id, tenant.MetadataKeyStoreTestUntil),
			r.meta(t, id, appstore.MetaOriginalTransaction), r.meta(t, id, tenant.MetadataKeyPlan))
	}
	// A later sandbox Solo on it gets nothing: it has money on it now, and it had its grant.
	if _, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-again", "orig-sb-again", token, now.Add(time.Hour)), appstore.Caller{TenantID: id}); !errors.Is(err, appstore.ErrSandbox) {
		t.Fatalf("a sandbox Solo after real money: %v", err)
	}
}

// Invariant: a sandbox Solo on an account that takes sandbox purchases applies as Solo, whatever test grant it had
// before
// Category: money
// Attack: 10 Dec, a Play licence tester's account had a test grant on 7 Dec and was put on the store test list on 8 Dec.
// Its new sandbox Solo was applied (200, "plan applied" three times), but the grant's past marker stayed, so the account
// read as the trial and the app showed no plan
// Refused: nothing refused: the purchase ends the old grant first, as real money does, then applies as usual
func TestASandboxSoloOnAListedAccountEndsItsOldTestGrant(t *testing.T) {
	ctx := context.Background()
	r, _, _ := testRig(t)
	id, token := r.account(t, map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTrial)})
	if res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-1", "orig-grant", token, now.Add(time.Hour)), appstore.Caller{TenantID: id}); err != nil || res.Action != "solo_test" {
		t.Fatalf("the test grant: %+v %v", res, err)
	}
	if err := r.tenants.SetMetadata(ctx, id, tenant.MetadataKeyStoreTestUntil, time.Now().Add(-48*time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	// Listed afterwards: its sandbox purchases now bill it as real ones would.
	r.p.WithSandboxAccounts(id)
	res, err := r.p.Purchased(ctx, sandboxSolo(t, r, "s-2", "orig-listed", token, time.Now().Add(5*time.Minute)), appstore.Caller{TenantID: id})
	if err != nil || res.Action != "solo" {
		t.Fatalf("the listed account's Solo: %+v %v", res, err)
	}
	got, _ := r.tenants.Get(ctx, id)
	if tenant.PlanFor(got).Canonical != tenant.PlanSolo || r.meta(t, id, tenant.MetadataKeyStoreTestUntil) != "" ||
		r.meta(t, id, appstore.MetaOriginalTransaction) != "orig-listed" {
		t.Fatalf("plan %s, marker %v, subscription %v", tenant.PlanFor(got).Canonical, r.meta(t, id, tenant.MetadataKeyStoreTestUntil),
			r.meta(t, id, appstore.MetaOriginalTransaction))
	}
}

// Invariant: a store purchase ends an old test grant's plan only while the grant still holds it; a plan set since (an
// internal plan, a Team billed by Stripe) stays as it was, and only the grant's past marker goes
// Category: money
// Attack: ending the grant on every sandbox purchase from an account that takes them would turn an internal account
// with an old marker into the store's Solo, and a listed Team billed by Stripe into a Solo billed by the store while
// Stripe still bills the Team; real money ending a grant did the same to either
// Refused: the purchase is refused as on main (not Solo, or billed elsewhere), and the plan, its billing and its seats
// stay
func TestAnOldTestGrantNeverEndsAPlanSetSince(t *testing.T) {
	ctx := context.Background()
	prodSolo := func(r *rig, id, orig, token string) appstore.Transaction {
		m := txn(id, r.catalog.Solo.AppleProduct, token, now, now.AddDate(0, 1, 0))
		m["originalTransactionId"] = orig
		return decoded(t, m)
	}
	past := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	cases := []struct {
		name   string
		meta   map[string]any
		listed bool
		real   bool
	}{
		{"an internal account, a sandbox Solo", map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanInternal)}, false, false},
		{"an internal account, real money", map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanInternal)}, false, true},
		{"a listed Team billed by Stripe, a sandbox Solo", map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTeam),
			tenant.MetadataKeySeats: 3, tenant.MetadataKeyBillingSource: string(tenant.BillingStripe)}, true, false},
		{"a Team billed by Stripe, real money", map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanTeam),
			tenant.MetadataKeySeats: 3, tenant.MetadataKeyBillingSource: string(tenant.BillingStripe)}, false, true},
	}
	for i, c := range cases {
		r, _, _ := testRig(t)
		meta := map[string]any{tenant.MetadataKeyStoreTestUntil: past}
		for k, v := range c.meta {
			meta[k] = v
		}
		id, token := r.account(t, meta)
		if c.listed {
			r.p.WithSandboxAccounts(id)
		}
		before, _ := r.tenants.Get(ctx, id)
		orig := fmt.Sprintf("orig-%d", i)
		purchase := sandboxSolo(t, r, fmt.Sprintf("s-%d", i), orig, token, time.Now().Add(5*time.Minute))
		if c.real {
			purchase = prodSolo(r, fmt.Sprintf("p-%d", i), orig, token)
		}
		_, err := r.p.Purchased(ctx, purchase, appstore.Caller{TenantID: id})
		if !errors.Is(err, appstore.ErrNotSolo) && !errors.Is(err, appstore.ErrBilledElsewhere) {
			t.Errorf("%s: %v, want refused as not Solo or billed elsewhere", c.name, err)
		}
		got, _ := r.tenants.Get(ctx, id)
		for _, k := range []string{tenant.MetadataKeyPlan, tenant.MetadataKeyBillingSource, tenant.MetadataKeySeats} {
			if fmt.Sprint(got.Metadata[k]) != fmt.Sprint(before.Metadata[k]) {
				t.Errorf("%s: %s is %v, was %v", c.name, k, got.Metadata[k], before.Metadata[k])
			}
		}
		if tenant.PlanFor(got).Canonical != tenant.PlanFor(before).Canonical {
			t.Errorf("%s: reads as %s, was %s", c.name, tenant.PlanFor(got).Canonical, tenant.PlanFor(before).Canonical)
		}
	}
}
