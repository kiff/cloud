package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: what's kept of a Card for its warnings goes when it's said to: the clock's own look once it's done, a call's after seven days
// Category: privacy, availability
// Attack: the clock looks at each Card every minute and each look leaves a copy of the Card; or more copies come of age in a minute than
// one clean-up takes, so they outlive their seven days and fill the disk
// Refused: a look of the clock's leaves none; and one clean-up takes all that's older, however many, and nothing younger or unfinished
func TestPostgresWarningWorkGoesWhenItsDue(t *testing.T) {
	pool := requirePostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const tenantID = "pg-card-warning-kept"
	seedTenant(t, pool, tenantID)
	s := mandate.NewPostgresStore(pool)
	a := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowRollingHour}
	m := mandate.Mandate{ID: "kept-card", TenantID: tenantID, Subject: "agent-a", Holders: []string{"agent-a"}, Aggregates: []mandate.Aggregate{a}}
	if err := s.Issue(ctx, m, "admin"); err != nil {
		t.Fatal(err)
	}
	count := func(where string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.mandate_warning_work WHERE tenant_id=$1 AND `+where, tenantID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Each pass takes twenty, of every account there is.
	drain := func() {
		t.Helper()
		for count("completed_at IS NULL") > 0 {
			if err := s.ProcessWarningWork(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	drain()
	calls := count("completed_at IS NOT NULL")
	if calls == 0 {
		t.Fatal("the Card's own change left nothing: what follows would show nothing")
	}
	for range 3 { // three minutes
		if _, err := pool.Exec(ctx, `UPDATE cloud_meta.mandate_warning_episodes SET observed_at=now()-interval '2 minutes' WHERE tenant_id=$1`, tenantID); err != nil {
			t.Fatal(err)
		}
		if err := s.ScheduleWarningObservations(ctx); err != nil {
			t.Fatal(err)
		}
		if n := count("completed_at IS NULL AND transaction_key IS NULL"); n != 1 {
			t.Fatalf("the clock put %d looks at the Card, want 1", n)
		}
		drain()
		var ago time.Duration
		if err := pool.QueryRow(ctx, `SELECT now()-min(observed_at) FROM cloud_meta.mandate_warning_episodes WHERE tenant_id=$1`, tenantID).Scan(&ago); err != nil || ago > time.Minute {
			t.Fatalf("the clock's look wasn't made: %s ago, %v", ago, err)
		}
		if n := count("TRUE"); n != calls {
			t.Fatalf("%d copies of the Card are kept after the clock's look, want the %d of its own changes", n, calls)
		}
	}
	put := func(n int, key, completed string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.mandate_warning_work(tenant_id,mandate_id,observed_at,available_at,card,transaction_key,completed_at)
			SELECT $1,$2,now()-interval '9 days',now()+interval '1 hour','{}',$3||g,`+completed+` FROM generate_series(1,$4) g`, tenantID, m.ID, key, n); err != nil {
			t.Fatal(err)
		}
	}
	put(2500, "old-", "now()-interval '7 days 1 minute'")
	put(3, "young-", "now()-interval '6 days 23 hours'")
	put(2, "unfinished-", "NULL::timestamptz")
	if err := s.ScheduleWarningObservations(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count("completed_at<now()-interval '7 days'"); n != 0 {
		t.Errorf("%d copies outlive their seven days after one clean-up", n)
	}
	if n := count("transaction_key LIKE 'young-%' OR transaction_key LIKE 'unfinished-%'"); n != 5 {
		t.Errorf("%d of the 5 that are younger or unfinished are left", n)
	}
}
