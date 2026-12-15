package meter

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The refusals of a line's hold.
var (
	// ErrPhoneHoldNotFound: no hold of this account has this id.
	ErrPhoneHoldNotFound = errors.New("meter: no such phone hold")
	// ErrPhoneHoldTaken: the approval has a hold already.
	ErrPhoneHoldTaken = errors.New("meter: the approval has a phone hold")
)

// InsertPhoneHold keeps h in tx. The caller holds the account's credit
// lock (LockVoice, as voice's and the browser's holds take) and worked out
// h's cap under it.
func (p *Postgres) InsertPhoneHold(ctx context.Context, tx pgx.Tx, h PhoneHold) error {
	if h.Approval == "" || h.HeldCredits <= 0 {
		return errors.New("meter: a phone hold needs its approval and its credits")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.phone_holds (id, tenant_id, approval_id, operation_id, period_start, period_end, made_at,
		       held_credits)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		h.ID, h.Tenant, h.Approval, h.Operation, h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC(), h.HeldCredits)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "phone_holds_tenant_id_approval_id_key" {
		return ErrPhoneHoldTaken
	}
	if err != nil {
		return fmt.Errorf("meter: keep phone hold: %w", err)
	}
	return nil
}

const phoneHoldColumns = `id, tenant_id, approval_id, operation_id, period_start, period_end, made_at, held_credits, settled_at, charged`

func scanPhoneHold(row pgx.Row) (PhoneHold, error) {
	var h PhoneHold
	if err := row.Scan(&h.ID, &h.Tenant, &h.Approval, &h.Operation, &h.PeriodStart, &h.PeriodEnd, &h.Made, &h.HeldCredits,
		&h.Settled, &h.Charged); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PhoneHold{}, ErrPhoneHoldNotFound
		}
		return PhoneHold{}, err
	}
	h.PeriodStart, h.PeriodEnd, h.Made = h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC()
	if h.Settled != nil {
		t := h.Settled.UTC()
		h.Settled = &t
	}
	return h, nil
}

// SettlePhoneHold settles tenantID's hold id: claimed, its credits become a
// counted run, phone:<id>, in the period it was made in; not claimed, it's
// released and nothing is charged. It settles once: a hold already settled
// is answered as it stands, unchanged.
func (p *Postgres) SettlePhoneHold(ctx context.Context, tenantID, id string, claimed bool, now time.Time) (PhoneHold, error) {
	if id == "" || tenantID == "" {
		return PhoneHold{}, ErrPhoneHoldNotFound
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return PhoneHold{}, fmt.Errorf("meter: phone hold: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h, err := scanPhoneHold(tx.QueryRow(ctx, `SELECT `+phoneHoldColumns+` FROM cloud_meta.phone_holds
		 WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenantID))
	if err != nil {
		return PhoneHold{}, err
	}
	if h.Settled != nil {
		return h, nil
	}
	if err := settlePhone(ctx, tx, &h, claimed, now); err != nil {
		return PhoneHold{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PhoneHold{}, fmt.Errorf("meter: phone hold: %w", err)
	}
	return h, nil
}

func settlePhone(ctx context.Context, tx pgx.Tx, h *PhoneHold, claimed bool, now time.Time) error {
	at := now.UTC()
	tag, err := tx.Exec(ctx, `UPDATE cloud_meta.phone_holds SET settled_at = $2, charged = $3
		 WHERE id = $1 AND settled_at IS NULL`, h.ID, at, claimed)
	if err != nil {
		return fmt.Errorf("meter: settle phone hold: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("meter: settle phone hold %s: settled already", h.ID)
	}
	if claimed {
		ended := minTime(h.Made, h.PeriodEnd.Add(-time.Millisecond))
		if _, err := tx.Exec(ctx, `
			INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, trigger, source, started_at, ended_at,
			       cost_micro_usd, counted, credits)
			VALUES ($1, $2, '', 'phone', 'line', $3, $3, 0, TRUE, $4)`,
			h.Tenant, PhoneRunID(h.ID), ended, h.HeldCredits); err != nil {
			return fmt.Errorf("meter: keep phone run: %w", err)
		}
	}
	h.Settled, h.Charged = &at, claimed
	return nil
}

// SweepPhoneHolds releases each hold still open PhoneHoldBound after it was
// made: its claim's answer never came, so nothing is charged. It returns
// how many it released.
func (p *Postgres) SweepPhoneHolds(ctx context.Context, now time.Time) (int, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, tenant_id FROM cloud_meta.phone_holds
		 WHERE settled_at IS NULL AND made_at < $1 ORDER BY made_at LIMIT 500`, now.Add(-PhoneHoldBound).UTC())
	if err != nil {
		return 0, fmt.Errorf("meter: ended phone holds: %w", err)
	}
	type key struct{ id, tenant string }
	keys, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (key, error) {
		var k key
		return k, r.Scan(&k.id, &k.tenant)
	})
	if err != nil {
		return 0, fmt.Errorf("meter: ended phone holds: %w", err)
	}
	n := 0
	var errs []error
	for _, k := range keys {
		h, err := p.SettlePhoneHold(ctx, k.tenant, k.id, false, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if h.Settled != nil && !h.Charged {
			n++
		}
	}
	return n, errors.Join(errs...)
}

// OpenPhoneHolds are up to limit holds still open, oldest first: the ones
// whose claim's outcome settles them.
func (p *Postgres) OpenPhoneHolds(ctx context.Context, limit int) ([]PhoneHold, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+phoneHoldColumns+` FROM cloud_meta.phone_holds
		 WHERE settled_at IS NULL ORDER BY made_at LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("meter: open phone holds: %w", err)
	}
	defer rows.Close()
	var out []PhoneHold
	for rows.Next() {
		h, err := scanPhoneHold(rows)
		if err != nil {
			return nil, fmt.Errorf("meter: open phone holds: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// PrunePhone deletes the holds settled more than PhoneHoldKept before now.
func (p *Postgres) PrunePhone(ctx context.Context, now time.Time) error {
	if _, err := p.pool.Exec(ctx, `DELETE FROM cloud_meta.phone_holds WHERE settled_at < $1`, now.Add(-PhoneHoldKept).UTC()); err != nil {
		return fmt.Errorf("meter: prune phone holds: %w", err)
	}
	return nil
}
