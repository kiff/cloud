package appstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoralerts"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// App Review buys in Apple's Sandbox against the production server, on an
// account its reviewer made a minute before (1 Dec: two reviewers' fresh
// accounts, a Solo bought on each, refused as test purchases, and the build
// rejected because "the plan did not reflect"). No build, header or receipt
// field marks a review account, so listing accounts ahead of time can't work.
//
// A test grant is the bounded answer: a Sandbox Solo on an account that never
// paid is applied as a test Solo, marked so (tenant.MetadataKeyStoreTestUntil),
// for TestGrantDays at most, once per account and once per subscription, at
// most TestGrantsPerDay a day across all accounts, and only while it's turned on
// (WithTestGrants). Its credits are Solo's included ones for the one period
// it runs in. A Sandbox pack credits nothing (ErrSandbox, as before). A
// Production transaction never comes here. Who can make a Sandbox JWS for this
// app at all: App Review, the app's TestFlight testers, and builds its team
// signs; Apple signs each one, and nobody else can.
//
// Google Play's test purchases get the same grant, with the same bounds, under
// their own switch: a licence tester's first Solo on a fresh account (customer
// zero's journey runs as one). Who can make a Play test purchase for this app:
// only the accounts on its Play Console licence-testing list. KIFF reads each
// purchase back from the Play API with its own service account, and the test
// mark is Google's answer, never the app's. The grants of both stores share one
// table and one day's cap.

const (
	// TestGrantDays is the most a test grant runs, whatever Apple's sandbox
	// renewals say: a sandbox "month" is minutes.
	TestGrantDays = 7
	// TestGrantMinHours is the least it runs, so a reviewer who looks again
	// after the sandbox subscription lapsed still sees the plan.
	TestGrantMinHours = 24
	// TestGrantsPerDay is how many test grants a UTC day may make across all
	// accounts; past it, a Sandbox Solo is refused as before.
	TestGrantsPerDay = 10
	// TestGrantsAlertAt is the day's count that raises the operators' alert.
	TestGrantsAlertAt = 5
	// AlertKindTestGrants is the operators' alert for the day's test grants.
	AlertKindTestGrants = "store_test_grants"
)

// TestGrant is one account's test grant.
type TestGrant struct {
	TenantID            string
	OriginalTransaction string
	Product             string
	GrantedAt, Until    time.Time
}

// TestGrants keeps the test grants.
type TestGrants interface {
	// Grant records g unless its account or its subscription had one, or
	// the UTC day of g.GrantedAt reached limit: granted false then. today is
	// the day's count with g, when granted.
	Grant(ctx context.Context, g TestGrant, limit int) (granted bool, today int, err error)
	// Of is the account's test grant, if it had one.
	Of(ctx context.Context, tenantID string) (TestGrant, bool, error)
}

// WithTestGrants turns test grants on: a Sandbox Solo on an account that never
// paid becomes a test Solo, kept in grants, with the operators alerted on the
// day's count. Without it, every Sandbox purchase on an unlisted account is
// refused (ErrSandbox), as before. Per store: each store's processor is
// turned on by its own switch.
func (p *Processor) WithTestGrants(grants TestGrants, alerts operatoralerts.Store) *Processor {
	p.testGrants, p.testAlerts = grants, alerts
	return p
}

// testSolo applies a Sandbox Solo on an account takesSandbox doesn't list, as
// a test grant when every bound holds; ErrSandbox otherwise. A second Sandbox
// Solo on the account (a renewal, a resubscription) changes nothing: the
// grant's time is its own.
func (p *Processor) testSolo(ctx context.Context, res billing.Result, t tenant.Tenant, kind string, txn Transaction) (billing.Result, error) {
	refuse := func(why string) (billing.Result, error) {
		p.logger.WarnContext(ctx, "appstore: test purchase refused on an account that takes only real ones",
			slog.String("tenant", t.ID), transactionRef(txn.TransactionID), slog.String("type", kind), slog.String("why", why))
		return res, ErrSandbox
	}
	if had, ok, err := p.testGrants.Of(ctx, t.ID); err != nil {
		return res, err
	} else if ok {
		// Once per account: the grant stands as it was, and nothing more is given.
		if had.OriginalTransaction == txn.OriginalTransactionID {
			res.Duplicate = true
			return res, nil
		}
		return refuse("the account had its test grant")
	}
	switch paid, err := p.neverPaid(ctx, t); {
	case err != nil:
		return res, err
	case !paid:
		return refuse("the account has, or had, money on it")
	}
	now := p.now().UTC()
	until := testUntil(now, txn.Expires())
	granted, today, err := p.testGrants.Grant(ctx, TestGrant{TenantID: t.ID, OriginalTransaction: txn.OriginalTransactionID,
		Product: txn.ProductID, GrantedAt: now, Until: until}, TestGrantsPerDay)
	if err != nil {
		return res, err
	}
	if !granted {
		return refuse("no test grant: the subscription had one, or the day's " + strconv.Itoa(TestGrantsPerDay) + " were made")
	}
	p.logger.InfoContext(ctx, "appstore: store test grant", slog.String("tenant", t.ID), slog.String("product", txn.ProductID),
		slog.Time("until", until), slog.Int("today", today))
	p.alertTestGrants(ctx, today)
	// Solo, for one period from now to until: its included credits and tasks once (Solo's full allowance for a period
	// of 24 h to 7 days), never a paid plan's renewals.
	return p.write(ctx, res, t.ID, "solo_test", map[string]any{
		tenant.MetadataKeyStoreTestUntil: until.Format(time.RFC3339),
		tenant.MetadataKeyBillingSource:  string(p.store.Billing),
		p.store.MetaSubscription:         txn.OriginalTransactionID,
		p.store.MetaExpiresAt:            until.Format(time.RFC3339),
		tenant.MetadataKeyPlan:           string(tenant.PlanSolo),
		// Solo's credits whatever the product bought: a test Plus or Max never gives a tier's.
		tenant.MetadataKeySoloTier:    string(tenant.TierSolo),
		tenant.MetadataKeyPeriodStart: now.Format(time.RFC3339),
		tenant.MetadataKeyPeriodEnd:   until.Format(time.RFC3339),
		billing.MetaBillingStatus:     billing.StatusActive,
	})
}

// endTestGrant takes a store test grant off t, whole, when real money arrives on it: the marker, the sandbox
// subscription and its expiry, the billing source and the plan it set. A grant still running ends now; the purchase
// then applies as on an account that never had one (never as a second subscription, never stuck behind the ended
// marker). t as it now is; unchanged when it had no grant.
func (p *Processor) endTestGrant(ctx context.Context, t tenant.Tenant) (tenant.Tenant, error) {
	if _, ok := tenant.StoreTestUntil(t); !ok {
		return t, nil
	}
	if !tenant.StoreTestHoldsPlan(t) {
		// Another write set the plan since the grant (an operator's internal plan, a Team billed by Stripe): only the
		// grant's marker goes, and the plan, its billing and its store keys stay as that write left them.
		if err := p.tenants.SetMetadata(ctx, t.ID, tenant.MetadataKeyStoreTestUntil, ""); err != nil {
			return t, fmt.Errorf("appstore: end the test grant: %w", err)
		}
		p.logger.InfoContext(ctx, "appstore: an old store test grant's marker cleared; the plan was set since", slog.String("tenant", t.ID))
		return p.tenants.Get(ctx, t.ID)
	}
	set := map[string]any{
		tenant.MetadataKeyStoreTestUntil: "",
		tenant.MetadataKeyBillingSource:  "",
		tenant.MetadataKeyPlan:           string(tenant.PlanTrial),
		billing.MetaBillingStatus:        "",
	}
	// The grant's subscription and expiry, under this store's keys (and the App Store's, the first store with
	// grants). A grant the other store made, ended by real money here, leaves that store's two keys: nothing reads
	// them while the account's billing source isn't that store, and the grant's later renewals there change nothing
	// (testSolo: the grant had them).
	for _, k := range []string{MetaOriginalTransaction, MetaExpiresAt, p.store.MetaSubscription, p.store.MetaExpiresAt} {
		if k != "" {
			set[k] = ""
		}
	}
	for k, v := range set {
		if err := p.tenants.SetMetadata(ctx, t.ID, k, v); err != nil {
			return t, fmt.Errorf("appstore: end the test grant: %w", err)
		}
	}
	p.logger.InfoContext(ctx, "appstore: store test grant ended by a real purchase", slog.String("tenant", t.ID))
	return p.tenants.Get(ctx, t.ID)
}

// neverPaid says t has no money on it, ever: no plan billed by anyone, no
// plan beyond the trial, and no pack of credits bought.
func (p *Processor) neverPaid(ctx context.Context, t tenant.Tenant) (bool, error) {
	if tenant.BillingSourceOf(t) != tenant.BillingNone {
		return false, nil
	}
	if tenant.PlanFor(t).Canonical != tenant.PlanTrial {
		return false, nil
	}
	read, ok := p.credits.(packs.BoughtRead)
	if !ok {
		// Unknowable: refused rather than guessed.
		return false, nil
	}
	bought, err := read.BoughtPacks(ctx, t.ID)
	if err != nil {
		return false, err
	}
	return len(bought) == 0, nil
}

// testUntil is how long a test grant runs from now: Apple's expiry, at least
// TestGrantMinHours and at most TestGrantDays.
func testUntil(now, expires time.Time) time.Time {
	floor, ceil := now.Add(TestGrantMinHours*time.Hour), now.AddDate(0, 0, TestGrantDays)
	switch {
	case expires.Before(floor):
		return floor
	case expires.After(ceil):
		return ceil
	}
	return expires
}

// alertTestGrants raises the operators' alert once the day's count reaches
// TestGrantsAlertAt, and again on each grant past it: a leaked TestFlight
// invitation shows here first. Best effort: a failed alert is logged.
func (p *Processor) alertTestGrants(ctx context.Context, today int) {
	if p.testAlerts == nil || today < TestGrantsAlertAt {
		return
	}
	_, err := p.testAlerts.Upsert(ctx, operatoralerts.Upsert{Kind: AlertKindTestGrants, Severity: "warning",
		Detail: strconv.Itoa(today) + " store test grants today, the last one " + p.store.Name + "'s (the cap is " + strconv.Itoa(TestGrantsPerDay) +
			"): turn KIFF_APPLE_SANDBOX_ANY or KIFF_GOOGLE_SANDBOX_ANY off if they aren't App Review's or our testers'"}, p.now())
	if err != nil {
		p.logger.ErrorContext(ctx, "appstore: test grants alert not raised", slog.Int("today", today), slog.String("err", err.Error()))
	}
}

// PostgresTestGrants keeps the test grants in cloud_meta.apple_test_grants.
type PostgresTestGrants struct{ pool *pgxpool.Pool }

// NewPostgresTestGrants keeps the test grants in pool.
func NewPostgresTestGrants(pool *pgxpool.Pool) *PostgresTestGrants {
	return &PostgresTestGrants{pool: pool}
}

// Grant records g under one lock, so the day's cap holds under concurrent grants.
func (s *PostgresTestGrants) Grant(ctx context.Context, g TestGrant, limit int) (bool, int, error) {
	granted, today := false, 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('cloud_meta.apple_test_grants'))`); err != nil {
			return err
		}
		day := g.GrantedAt.UTC().Truncate(24 * time.Hour)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.apple_test_grants WHERE granted_at >= $1 AND granted_at < $2`,
			day, day.Add(24*time.Hour)).Scan(&today); err != nil {
			return err
		}
		if today >= limit {
			return nil
		}
		tag, err := tx.Exec(ctx, `INSERT INTO cloud_meta.apple_test_grants (tenant_id, original_transaction, product, granted_at, until)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, g.TenantID, g.OriginalTransaction, g.Product, g.GrantedAt.UTC(), g.Until.UTC())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			granted, today = true, today+1
		}
		return nil
	})
	return granted, today, err
}

// Of is the account's test grant.
func (s *PostgresTestGrants) Of(ctx context.Context, tenantID string) (TestGrant, bool, error) {
	g := TestGrant{TenantID: tenantID}
	err := s.pool.QueryRow(ctx, `SELECT original_transaction, product, granted_at, until FROM cloud_meta.apple_test_grants WHERE tenant_id = $1`,
		tenantID).Scan(&g.OriginalTransaction, &g.Product, &g.GrantedAt, &g.Until)
	if errors.Is(err, pgx.ErrNoRows) {
		return TestGrant{}, false, nil
	}
	if err != nil {
		return TestGrant{}, false, fmt.Errorf("appstore: read test grant: %w", err)
	}
	return g, true, nil
}

// MemoryTestGrants keeps the test grants in memory, for tests and an API with no database.
type MemoryTestGrants struct {
	mu     sync.Mutex
	grants []TestGrant
}

// Grant records g, as the Postgres store does. (It stops counting the day at a conflicting row: for tests only.)
func (m *MemoryTestGrants) Grant(_ context.Context, g TestGrant, limit int) (bool, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	day := g.GrantedAt.UTC().Truncate(24 * time.Hour)
	today := 0
	for _, x := range m.grants {
		if x.TenantID == g.TenantID || x.OriginalTransaction == g.OriginalTransaction {
			return false, 0, nil
		}
		if !x.GrantedAt.UTC().Before(day) && x.GrantedAt.UTC().Before(day.Add(24*time.Hour)) {
			today++
		}
	}
	if today >= limit {
		return false, today, nil
	}
	m.grants = append(m.grants, g)
	return true, today + 1, nil
}

// Of is the account's test grant.
func (m *MemoryTestGrants) Of(_ context.Context, tenantID string) (TestGrant, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, g := range m.grants {
		if g.TenantID == tenantID {
			return g, true, nil
		}
	}
	return TestGrant{}, false, nil
}
