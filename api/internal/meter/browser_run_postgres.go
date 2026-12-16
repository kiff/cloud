package meter

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// A run's browser seconds (the owner's rate: 1 credit a browser minute,
// counted by the second, rounded up once per run with its AI credits; and
// the owner's yes: on every run, except one that failed on our side).
//
// Each of a run's settled holds adds its seconds to the run's row in
// run_browser. What the run's browser time has to pay is worked out from
// its report, billable_runs' row of the same run in the same account:
// RunCredits(its counted AI cost, its seconds), less what that row's own
// credits already pay. A run that failed on our side pays nothing for it. A
// run with no report yet pays nothing yet: its seconds count as held until
// the report, and once its first hold's period has ended with none, they're
// charged on their own, rounded once (SweepRunBrowser). A run that failed on
// our side reports too (kiff/agents run.Reporting: every run that ends having
// used AI is reported, from any path, with its status), so it's free by its
// report; a run that never reports is a lost report or a run id the caller
// made up, which is never free.
//
// What it pays is kept as rows browser-run:<run>:<its total so far>, each
// the growth since the last one, so a row is never changed once written and
// each is taken from the balance once, as any run's. Totals only grow, so
// a late hold adds only what the one rounding grew by.

// runBrowserLock serializes, within tenantID's run, a hold's settle and the
// run's report, so whichever comes second sees the other's committed rows.
func runBrowserLock(ctx context.Context, tx pgx.Tx, tenantID, run string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('run_browser:' || $1 || ':' || $2))`, tenantID, run); err != nil {
		return fmt.Errorf("meter: run %s's browser lock: %w", run, err)
	}
	return nil
}

// addRunBrowser adds a settled hold's seconds to its run's, then charges
// what the run now pays, in tx.
func addRunBrowser(ctx context.Context, tx pgx.Tx, h BrowserHold, seconds int64, now time.Time) error {
	if err := runBrowserLock(ctx, tx, h.Tenant, h.Run); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.run_browser (tenant_id, run_id, period_start, period_end, first_at, last_at, seconds)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tenant_id, run_id) DO UPDATE SET seconds = run_browser.seconds + EXCLUDED.seconds,
		       last_at = GREATEST(run_browser.last_at, EXCLUDED.last_at)`,
		h.Tenant, h.Run, h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC(),
		h.Made.Add(time.Duration(seconds)*time.Second).UTC(), seconds); err != nil {
		return fmt.Errorf("meter: run %s's browser seconds: %w", h.Run, err)
	}
	_, err := chargeRunBrowser(ctx, tx, h.Tenant, h.Run, now, false)
	return err
}

// chargeRunBrowser keeps what tenantID's run's browser time pays and isn't
// kept yet, in tx, which holds the run's lock. With no report, it charges
// only when the run was charged alone already, or when sweep is set and
// its period has ended (then alone). It answers whether it charged alone
// for the first time.
func chargeRunBrowser(ctx context.Context, tx pgx.Tx, tenantID, run string, now time.Time, sweep bool) (bool, error) {
	var (
		seconds, charged         int64
		alone                    bool
		periodStart, periodEnd   time.Time
		firstAt, lastAt          time.Time
		agent, runtimeAgent      string
		setup, counted           bool
		free                     string
		cost, aiCredits          int64
		ended                    time.Time
		reported, aloneFirstTime bool
	)
	err := tx.QueryRow(ctx, `SELECT seconds, charged, alone, period_start, period_end, first_at, last_at
		 FROM cloud_meta.run_browser WHERE tenant_id = $1 AND run_id = $2 FOR UPDATE`, tenantID, run).
		Scan(&seconds, &charged, &alone, &periodStart, &periodEnd, &firstAt, &lastAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // the run browsed nothing
	}
	if err != nil {
		return false, fmt.Errorf("meter: run %s's browser seconds: %w", run, err)
	}
	err = tx.QueryRow(ctx, `SELECT agent_id, runtime_agent, setup, counted, free, cost_micro_usd, credits, ended_at
		 FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND run_id = $2`, tenantID, run).
		Scan(&agent, &runtimeAgent, &setup, &counted, &free, &cost, &aiCredits, &ended)
	switch {
	case err == nil:
		reported = true
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return false, fmt.Errorf("meter: run %s's report: %w", run, err)
	}
	var total int64
	switch {
	case reported && free == FreeFailed:
		total = 0 // failed on our side: its browser time is free too
	case reported:
		ai := int64(0)
		if counted {
			ai = cost
		}
		total = RunCredits(ai, seconds) - aiCredits
	case alone || (sweep && !now.Before(periodEnd.Add(RunReportGrace))):
		aloneFirstTime = !alone
		alone = true
		total = BrowserCredits(seconds)
	default:
		return false, nil // its report may still come: held meanwhile
	}
	if delta := total - charged; delta > 0 {
		last := periodEnd.Add(-time.Millisecond)
		started := minTime(firstAt, last)
		end := minTime(lastAt, last)
		if reported {
			started, end = minTime(firstAt, ended), ended
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, runtime_agent, setup, trigger, source,
			       started_at, ended_at, cost_micro_usd, counted, credits)
			VALUES ($1, $2, $3, $4, $5, 'browser', 'run', $6, $7, 0, TRUE, $8)`,
			tenantID, RunBrowserRowID(run, total), agent, runtimeAgent, setup, started.UTC(), end.UTC(), delta); err != nil {
			return false, fmt.Errorf("meter: keep run %s's browser credits: %w", run, err)
		}
		charged = total
	}
	if _, err := tx.Exec(ctx, `UPDATE cloud_meta.run_browser SET charged = $3, alone = $4 WHERE tenant_id = $1 AND run_id = $2`,
		tenantID, run, charged, alone); err != nil {
		return false, fmt.Errorf("meter: run %s's browser seconds: %w", run, err)
	}
	return aloneFirstTime, nil
}

// RunBrowserRowID is the row a run's browser credits are kept as, once its
// total is total: each growth its own row.
func RunBrowserRowID(run string, total int64) string {
	return "browser-run:" + run + ":" + strconv.FormatInt(total, 10)
}

// SweepRunBrowser charges, on their own and rounded once, the browser
// seconds of each run with no report whose first hold's period ended
// RunReportGrace before now, so a report that never comes never makes them
// free, and one that comes on its last retry still counts. It
// answers how many runs it charged. A run it can't charge doesn't stop the
// others: its error is returned with theirs.
// RunReportGrace is how long after a period's end a run with no report waits before
// the sweep charges it alone: past the runtime's last retry of a usage report (kiff/agents
// run.UsageWaits: 5 min, 20 min, 1 h), so a run that failed on our side late in its period
// is free by its report, even one that came on a retry.
const RunReportGrace = 2 * time.Hour

func (p *Postgres) SweepRunBrowser(ctx context.Context, now time.Time) (int, error) {
	rows, err := p.pool.Query(ctx, `SELECT rb.tenant_id, rb.run_id FROM cloud_meta.run_browser rb
		 WHERE NOT rb.alone AND rb.period_end <= $1
		   AND NOT EXISTS (SELECT 1 FROM cloud_meta.billable_runs br WHERE br.tenant_id = rb.tenant_id AND br.run_id = rb.run_id)
		 ORDER BY rb.period_end LIMIT 500`, now.Add(-RunReportGrace).UTC())
	if err != nil {
		return 0, fmt.Errorf("meter: runs' browser seconds: %w", err)
	}
	type key struct{ tenant, run string }
	keys, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (key, error) {
		var k key
		return k, r.Scan(&k.tenant, &k.run)
	})
	if err != nil {
		return 0, fmt.Errorf("meter: runs' browser seconds: %w", err)
	}
	n := 0
	var errs []error
	for _, k := range keys {
		ok, err := p.sweepRunBrowserOne(ctx, k.tenant, k.run, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (p *Postgres) sweepRunBrowserOne(ctx context.Context, tenantID, run string, now time.Time) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("meter: sweep run %s's browser seconds: %w", run, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := runBrowserLock(ctx, tx, tenantID, run); err != nil {
		return false, err
	}
	ok, err := chargeRunBrowser(ctx, tx, tenantID, run, now, true)
	if err != nil {
		return false, err
	}
	return ok, tx.Commit(ctx)
}
