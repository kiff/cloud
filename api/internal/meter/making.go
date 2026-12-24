package meter

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// A person makes their tafs with Coach at KIFF's cost: with no plan, and on a
// plan once its credits and Coach's fair use are used. Nobody who makes one
// meets a limit. What's bounded is abuse: a ceiling on a UTC day, one for an
// account and one for every account together, since whoever makes one account
// can make a second.

// Making is that ceiling, in millionths of a US dollar.
type Making struct {
	// Account and All are the most the day's runs may cost: an account's, and
	// everyone's.
	Account, All int64
	// Run is the most one run may, set aside for it while it goes.
	Run int64
}

// MakingDay is the ceiling in force: a safety stop of 25 dollars a day for an
// account and 100 for every account together, which nobody who makes a taf is
// meant to meet. Both are the company's own decision, taken before anybody uses
// it: with a run's 6 set aside, 100 holds sixteen runs at once, so they're
// decided again before many do.
var MakingDay = Making{Account: 25_000_000, All: 100_000_000, Run: 6_000_000}

// WhyMaking is a run refused at the ceiling. It isn't about a plan, nor
// credits: it goes on the next day.
const WhyMaking = "making_paused"

// MakingHold is what's set aside for a run KIFF pays for.
type MakingHold struct {
	// MicroUSD is the most the run may cost; 0, and it doesn't start.
	MicroUSD int64
	// Last: it's all that's left of the day, and no other run holds any.
	Last bool
	// Running: nothing is left only because other runs hold it. They may cost
	// less, and then some is.
	Running bool
}

// HoldMaking sets aside what run, about to start, may cost KIFF today: c.Run,
// or what's left under c when that's less. What's left counts what the day's
// runs cost and what's set aside for the ones still going, the account's own
// and everyone's. It's decided under one lock, so runs started together can't
// each take the same money. The same run asking again keeps one hold.
//
// The run's report puts its cost in the hold's place (KeepRun). One that never
// reports counts on the day it was made, and no longer: a run may wait a week
// for its person, and people who left a chat open don't take the next day from
// everyone else. A run with no name could never be settled, so it's an error.
func (p *Postgres) HoldMaking(ctx context.Context, tenantID, run string, c Making, now time.Time) (MakingHold, error) {
	fail := func(err error) (MakingHold, error) {
		return MakingHold{}, fmt.Errorf("meter: set a run's cost aside: %w", err)
	}
	if run == "" {
		return fail(errors.New("the run has no name"))
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('making_holds'))`); err != nil {
		return fail(err)
	}
	from := now.UTC().Truncate(24 * time.Hour)
	var own, all, ownGoing, allGoing int64
	if err := tx.QueryRow(ctx, `
		SELECT (SELECT COALESCE(SUM(cost_micro_usd) FILTER (WHERE tenant_id = $1), 0)::bigint FROM cloud_meta.billable_runs WHERE on_kiff AND ended_at >= $3),
		       (SELECT COALESCE(SUM(cost_micro_usd), 0)::bigint FROM cloud_meta.billable_runs WHERE on_kiff AND ended_at >= $3),
		       (SELECT COALESCE(SUM(micro_usd) FILTER (WHERE tenant_id = $1), 0)::bigint FROM cloud_meta.making_holds WHERE made_at >= $3 AND NOT (tenant_id = $1 AND run_id = $2)),
		       (SELECT COALESCE(SUM(micro_usd), 0)::bigint FROM cloud_meta.making_holds WHERE made_at >= $3 AND NOT (tenant_id = $1 AND run_id = $2))`,
		tenantID, run, from).Scan(&own, &all, &ownGoing, &allGoing); err != nil {
		return fail(err)
	}
	left := min(c.Account-own, c.All-all)
	held := min(c.Run, c.Account-own-ownGoing, c.All-all-allGoing)
	if held <= 0 {
		return MakingHold{Running: left > 0}, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.making_holds (tenant_id, run_id, made_at, micro_usd) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, run_id) DO UPDATE SET made_at = EXCLUDED.made_at, micro_usd = EXCLUDED.micro_usd`,
		tenantID, run, now.UTC(), held); err != nil {
		return fail(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(err)
	}
	return MakingHold{MicroUSD: held, Last: held == left}, nil
}

// dropMakingHold lets go what was set aside for r, and says whether anything
// was: then KIFF pays for the run, whatever the account has when it ends.
func dropMakingHold(ctx context.Context, tx pgx.Tx, r RunReport) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM cloud_meta.making_holds WHERE tenant_id = $1 AND run_id = $2`, r.Tenant, r.Run)
	if err != nil {
		return false, fmt.Errorf("meter: run %s's hold: %w", r.Run, err)
	}
	return tag.RowsAffected() == 1, nil
}

// MakingSpent is what the runs KIFF paid for that ended on day (UTC) cost:
// tenantID's own, and every account's. It's what KIFF is told by, well below
// the ceiling (handlers' "no_plan_spend" line).
func (p *Postgres) MakingSpent(ctx context.Context, tenantID string, day time.Time) (account, all int64, err error) {
	from := day.UTC().Truncate(24 * time.Hour)
	if err := p.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_micro_usd) FILTER (WHERE tenant_id = $1), 0)::bigint, COALESCE(SUM(cost_micro_usd), 0)::bigint
		  FROM cloud_meta.billable_runs
		 WHERE on_kiff AND ended_at >= $2 AND ended_at < $3`, tenantID, from, from.Add(24*time.Hour)).Scan(&account, &all); err != nil {
		return 0, 0, fmt.Errorf("meter: the day's spend on making: %w", err)
	}
	return account, all, nil
}
