package meter

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SetupSpent is what Setup's (Coach's) runs of tenantID that ended in
// [from, to) cost, in millionths of a US dollar: what its fair use is
// measured against.
func (p *Postgres) SetupSpent(ctx context.Context, tenantID string, from, to time.Time) (int64, error) {
	var spent int64
	if err := p.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_micro_usd), 0)::bigint FROM cloud_meta.billable_runs
		 WHERE tenant_id = $1 AND setup AND ended_at >= $2 AND ended_at < $3`,
		tenantID, from.UTC(), to.UTC()).Scan(&spent); err != nil {
		return 0, fmt.Errorf("meter: setup's spend: %w", err)
	}
	return spent, nil
}

// NoPlanHold is what KIFF holds for a run started with no plan.
type NoPlanHold struct {
	// MicroUSD is the most the run may cost; 0, and it doesn't start.
	MicroUSD int64
	// Last: it's all that's left, and no other run holds any, so a run that
	// reaches it has used the allowance up. Without it, a run that stops there has
	// only reached its own share.
	Last bool
	// Running: nothing is left only because other runs hold it. They may cost
	// less, and then some is.
	Running bool
}

// HoldNoPlanRun holds what run, about to start, may cost tenantID, which has no
// plan: most, or what's left of NoPlanMicroUSD when that's less. What's left counts
// what the runs KIFF paid for there cost, Setup's and practice runs alike, those
// that ended at since or later (zero: all of them; tenant.NoPlanAllowanceFrom), and
// what's held for the other ones still going. It's decided under a lock on the
// account, so runs started together can't each take the same money. The same run
// asking again keeps one hold.
//
// The run's report lets its hold go (KeepRun); with none, it lapses after
// NoPlanHoldFor. A run with no name can't be let go, so nothing is held for it: the
// answer is only what it could have had.
func (p *Postgres) HoldNoPlanRun(ctx context.Context, tenantID, run string, most int64, since, now time.Time) (NoPlanHold, error) {
	fail := func(err error) (NoPlanHold, error) {
		return NoPlanHold{}, fmt.Errorf("meter: hold a run with no plan: %w", err)
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('no_plan_holds:' || $1))`, tenantID); err != nil {
		return fail(err)
	}
	var spent, going int64
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT COALESCE(SUM(cost_micro_usd), 0)::bigint FROM cloud_meta.billable_runs
		         WHERE tenant_id = $1 AND no_plan AND NOT counted AND ended_at >= $2),
		       (SELECT COALESCE(SUM(micro_usd), 0)::bigint FROM cloud_meta.no_plan_holds
		         WHERE tenant_id = $1 AND run_id <> $3 AND made_at > $4)`,
		tenantID, since.UTC(), run, now.Add(-NoPlanHoldFor).UTC()).Scan(&spent, &going); err != nil {
		return fail(err)
	}
	held := min(most, NoPlanMicroUSD-spent-going)
	if held <= 0 {
		return NoPlanHold{Running: spent < NoPlanMicroUSD}, nil
	}
	out := NoPlanHold{MicroUSD: held, Last: held == NoPlanMicroUSD-spent}
	if run == "" {
		return out, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.no_plan_holds (tenant_id, run_id, made_at, micro_usd) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, run_id) DO UPDATE SET made_at = EXCLUDED.made_at, micro_usd = EXCLUDED.micro_usd`,
		tenantID, run, now.UTC(), held); err != nil {
		return fail(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(err)
	}
	return out, nil
}

// dropNoPlanHold lets go what's held for r, and says whether anything was: then KIFF
// let the run start with no plan, whatever the account has when it ends.
func dropNoPlanHold(ctx context.Context, tx pgx.Tx, r RunReport) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM cloud_meta.no_plan_holds WHERE tenant_id = $1 AND run_id = $2`, r.Tenant, r.Run)
	if err != nil {
		return false, fmt.Errorf("meter: run %s's hold: %w", r.Run, err)
	}
	return tag.RowsAffected() == 1, nil
}

// PendingRunTenants lists the accounts with counted runs whose credits
// aren't yet taken from their balance.
func (p *Postgres) PendingRunTenants(ctx context.Context) ([]string, error) {
	rows, err := p.pool.Query(ctx, `SELECT DISTINCT tenant_id FROM cloud_meta.billable_runs WHERE counted AND settled_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("meter: pending runs: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("meter: pending runs: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// UnsettledRuns lists tenantID's counted runs that ended in [from, to)
// whose credits aren't yet taken from its balance, oldest first.
func (p *Postgres) UnsettledRuns(ctx context.Context, tenantID string, from, to time.Time) ([]UnsettledRun, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT run_id, ended_at, credits FROM cloud_meta.billable_runs
		 WHERE tenant_id = $1 AND counted AND settled_at IS NULL AND ended_at >= $2 AND ended_at < $3
		 ORDER BY ended_at, run_id`, tenantID, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("meter: unsettled runs: %w", err)
	}
	defer rows.Close()
	var out []UnsettledRun
	for rows.Next() {
		var u UnsettledRun
		if err := rows.Scan(&u.Run, &u.Ended, &u.Credits); err != nil {
			return nil, fmt.Errorf("meter: unsettled runs: %w", err)
		}
		u.Ended = u.Ended.UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// SettleRunsBefore settles every counted run of tenantID that ended
// before t, taking nothing: a plan whose credits come from no pack, or a
// period too old to draw for.
func (p *Postgres) SettleRunsBefore(ctx context.Context, tenantID string, t time.Time) error {
	if _, err := p.pool.Exec(ctx, `
		UPDATE cloud_meta.billable_runs SET settled_at = NOW()
		 WHERE tenant_id = $1 AND counted AND settled_at IS NULL AND ended_at < $2`, tenantID, t.UTC()); err != nil {
		return fmt.Errorf("meter: settle runs: %w", err)
	}
	return nil
}

// SettleRuns settles tenantID's named runs that are still unsettled: what
// they used is accounted for (within what's included, or billed).
func (p *Postgres) SettleRuns(ctx context.Context, tenantID string, runs []string) error {
	if len(runs) == 0 {
		return nil
	}
	if _, err := p.pool.Exec(ctx, `
		UPDATE cloud_meta.billable_runs SET settled_at = NOW()
		 WHERE tenant_id = $1 AND run_id = ANY($2::text[]) AND settled_at IS NULL`, tenantID, runs); err != nil {
		return fmt.Errorf("meter: settle runs: %w", err)
	}
	return nil
}
