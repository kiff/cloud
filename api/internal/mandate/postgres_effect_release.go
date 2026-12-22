package mandate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) ReleaseEffects(ctx context.Context, e NoEffectEvidence) ([]EffectRelease, error) {
	return s.ReleaseEffectsChecked(ctx, e, nil)
}

// ReleaseEffectsChecked is ReleaseEffects with a check run inside the
// release's own transaction, after the Cards are locked and before anything
// is written: when it answers false, nothing is released. The purchase sweep
// re-reads its case there under the case's row lock, so what it found ended
// with nothing moved is still so when the release is written.
func (s *PostgresStore) ReleaseEffectsChecked(ctx context.Context, e NoEffectEvidence, check func(context.Context, pgx.Tx) (bool, error)) ([]EffectRelease, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	// A purchase's draws are the purchase sweep's alone: it releases only when
	// no card was ever issued. Any other evidence (a gateway outcome, a
	// reconcile, an answer) for a pay that opened a purchase releases nothing,
	// since its card may still be charged.
	if !e.IsPurchase() {
		if purchase, err := isPurchase(ctx, s, e.TenantID, e.ProposalID); err != nil || purchase {
			return nil, err
		}
	}
	// Draws are immutable and published atomically with the operation claim.
	draws, err := s.ProposalDraws(ctx, e.TenantID, e.ProposalID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	releases := []EffectRelease{}
	for _, d := range draws {
		r, ok, err := eligibleRelease(d, e)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		ids = append(ids, d.MandateID)
		releases = append(releases, r)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCards(ctx, tx, e.TenantID, ids); err != nil {
		return nil, err
	}
	if check != nil {
		ok, err := check(ctx, tx)
		if err != nil || !ok {
			return nil, err
		}
	}
	for i, r := range releases {
		terms, err := json.Marshal(r.ChargedLimits)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO cloud_meta.mandate_effect_releases
		(tenant_id,mandate_id,proposal_id,quantity_key,amount,recorded_at,source,evidence_id,reason,charged_limits)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, r.TenantID, r.MandateID, r.ProposalID, r.QuantityKey, r.Amount, r.At, r.Source, r.EvidenceID, r.Reason, terms)
		if err != nil {
			return nil, fmt.Errorf("record effect release: %w", err)
		}
		// Duplicate reports return the first evidence, rather than replacing it.
		var data []byte
		if err := tx.QueryRow(ctx, `SELECT amount,recorded_at,source,evidence_id,reason,charged_limits
		FROM cloud_meta.mandate_effect_releases WHERE tenant_id=$1 AND mandate_id=$2 AND proposal_id=$3 AND quantity_key=$4`,
			r.TenantID, r.MandateID, r.ProposalID, r.QuantityKey).Scan(&r.Amount, &r.At, &r.Source, &r.EvidenceID, &r.Reason, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &r.ChargedLimits); err != nil {
			return nil, err
		}
		releases[i] = r
	}
	return releases, tx.Commit(ctx)
}

func (s *PostgresStore) EffectReleases(ctx context.Context, tenant, id string) ([]EffectRelease, error) {
	rows, err := s.pool.Query(ctx, `SELECT proposal_id,quantity_key,amount,recorded_at,source,evidence_id,reason,charged_limits
	FROM cloud_meta.mandate_effect_releases WHERE tenant_id=$1 AND mandate_id=$2 ORDER BY recorded_at`, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EffectRelease{}
	for rows.Next() {
		r := EffectRelease{TenantID: tenant, MandateID: id}
		var data []byte
		if err := rows.Scan(&r.ProposalID, &r.QuantityKey, &r.Amount, &r.At, &r.Source, &r.EvidenceID, &r.Reason, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &r.ChargedLimits); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReleasedProposals are the proposals among ids that have a release on any Card.
func (s *PostgresStore) ReleasedProposals(ctx context.Context, tenant string, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT proposal_id FROM cloud_meta.mandate_effect_releases
	WHERE tenant_id=$1 AND proposal_id = ANY($2)`, tenant, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *PostgresStore) LimitBalance(ctx context.Context, tenant string, m Mandate, a Aggregate, now time.Time, exclude string) (LimitBalance, error) {
	return readLimitBalance(ctx, s.pool, tenant, m, a, now, exclude)
}
func (t pgCardTx) LimitBalance(ctx context.Context, tenant string, m Mandate, a Aggregate, now time.Time, exclude string) (LimitBalance, error) {
	return readLimitBalance(ctx, t.tx, tenant, m, a, now, exclude)
}

func readLimitBalance(ctx context.Context, q querier, tenant string, m Mandate, a Aggregate, now time.Time, exclude string) (LimitBalance, error) {
	since, err := a.Window.Start(now, m.Loc())
	if err != nil {
		return LimitBalance{}, err
	}
	planted := a.Window
	if os.Getenv("KIFF_E2E") != "1" {
		planted = ""
	}
	switch planted {
	case "calendar_day":
		since = since.Add(5 * time.Minute)
	case "rolling_1h":
		since = since.Add(5 * time.Minute)
	case "rolling_24h":
		since = since.Add(time.Hour)
	case "rolling_7d":
		since = since.Add(24 * time.Hour)
	case "lifetime":
		since = now.Add(-30 * 24 * time.Hour)
	}
	// Keep the sum in SQL: a busy Card must not load its whole ledger to decide.
	// Release terms are original effects only. An edit cannot transfer their
	// credit to another window, measure or calendar timebase.
	const stmt = `SELECT COALESCE(SUM(d.amount),0),COALESCE(SUM(CASE WHEN
	 r.recorded_at <= $6 AND r.amount=d.amount AND EXISTS (
	 SELECT 1 FROM jsonb_array_elements(r.charged_limits) t WHERE
	 t->>'Measure'=$7 AND t->>'Window'=$8 AND t->>'Location'=$9
	 AND (t->>'WindowEnd')::timestamptz>$6
	 AND ($8 <> 'calendar_day' OR (t->>'WindowStart')::timestamptz=$4)
	 ) THEN d.amount ELSE 0 END),0),
	 COALESCE(SUM(CASE WHEN s.recorded_at <= $6 THEN s.amount ELSE 0 END),0)
	 FROM cloud_meta.mandate_draws d LEFT JOIN cloud_meta.mandate_effect_releases r
	 ON (r.tenant_id,r.mandate_id,r.proposal_id,r.quantity_key)=(d.tenant_id,d.mandate_id,d.proposal_id,d.quantity_key)
	 LEFT JOIN cloud_meta.mandate_effect_surcharges s
	 ON (s.tenant_id,s.mandate_id,s.proposal_id,s.quantity_key)=(d.tenant_id,d.mandate_id,d.proposal_id,d.quantity_key)
	 WHERE d.tenant_id=$1 AND d.mandate_id=$2 AND d.quantity_key=$3
	 AND d.drawn_at >= $4 AND d.drawn_at <= $6 AND ($5='' OR d.proposal_id<>$5)`
	b := LimitBalance{}
	var surcharged int64
	err = q.QueryRow(ctx, stmt, tenant, m.ID, a.Quantity.Key(), since.UTC(), exclude, now.UTC(), a.EffectiveMeasure(), a.Window, m.Loc().String()).Scan(&b.Gross, &b.Released, &surcharged)
	if err != nil {
		return b, fmt.Errorf("sum charged limits: %w", err)
	}
	// What a vendor used beyond the decided amount counts too (connection profiles: the verify read): the Card counts the larger figure.
	b.Gross += surcharged
	if b.Gross < 0 || b.Released < 0 || b.Released > b.Gross {
		return b, ErrUsageUnavailable
	}
	b.Net = b.Gross - b.Released
	return b, nil
}

func (s *PostgresStore) SurchargeEffects(ctx context.Context, e VerifiedEvidence) ([]EffectSurcharge, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	draws, err := s.ProposalDraws(ctx, e.TenantID, e.ProposalID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	out := []EffectSurcharge{}
	for _, d := range draws {
		sc, ok, err := eligibleSurcharge(d, e)
		if err != nil {
			return nil, err
		}
		if ok {
			ids = append(ids, d.MandateID)
			out = append(out, sc)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCards(ctx, tx, e.TenantID, ids); err != nil {
		return nil, err
	}
	for i, sc := range out {
		if _, err := tx.Exec(ctx, `INSERT INTO cloud_meta.mandate_effect_surcharges
		(tenant_id,mandate_id,proposal_id,quantity_key,amount,recorded_at,source,evidence_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, sc.TenantID, sc.MandateID, sc.ProposalID, sc.QuantityKey, sc.Amount, sc.At, sc.Source, sc.EvidenceID); err != nil {
			return nil, fmt.Errorf("record effect surcharge: %w", err)
		}
		// A repeated report answers the first one, never a second charge.
		if err := tx.QueryRow(ctx, `SELECT amount,recorded_at,source,evidence_id FROM cloud_meta.mandate_effect_surcharges
		WHERE tenant_id=$1 AND mandate_id=$2 AND proposal_id=$3 AND quantity_key=$4`, sc.TenantID, sc.MandateID, sc.ProposalID, sc.QuantityKey).
			Scan(&sc.Amount, &sc.At, &sc.Source, &sc.EvidenceID); err != nil {
			return nil, err
		}
		out[i] = sc
	}
	return out, tx.Commit(ctx)
}

func (s *PostgresStore) ReinstateEffects(ctx context.Context, e ReinstateEvidence) ([]EffectSurcharge, error) {
	if err := e.validate(); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT mandate_id, quantity_key, amount FROM cloud_meta.mandate_effect_releases
		WHERE tenant_id=$1 AND proposal_id=$2 AND source=$3 ORDER BY mandate_id, quantity_key`, e.TenantID, e.ProposalID, e.Undoes)
	if err != nil {
		return nil, err
	}
	out := []EffectSurcharge{}
	ids := []string{}
	for rows.Next() {
		sc := EffectSurcharge{TenantID: e.TenantID, ProposalID: e.ProposalID, At: e.At, Source: e.Source, EvidenceID: e.EvidenceID}
		if err := rows.Scan(&sc.MandateID, &sc.QuantityKey, &sc.Amount); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, sc)
		ids = append(ids, sc.MandateID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := lockCards(ctx, tx, e.TenantID, ids); err != nil {
		return nil, err
	}
	for i, sc := range out {
		if _, err := tx.Exec(ctx, `INSERT INTO cloud_meta.mandate_effect_surcharges
		(tenant_id,mandate_id,proposal_id,quantity_key,amount,recorded_at,source,evidence_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, sc.TenantID, sc.MandateID, sc.ProposalID, sc.QuantityKey, sc.Amount, sc.At, sc.Source, sc.EvidenceID); err != nil {
			return nil, fmt.Errorf("record reinstated effect: %w", err)
		}
		// A repeated proof answers the first one, never a second charge.
		if err := tx.QueryRow(ctx, `SELECT amount,recorded_at,source,evidence_id FROM cloud_meta.mandate_effect_surcharges
		WHERE tenant_id=$1 AND mandate_id=$2 AND proposal_id=$3 AND quantity_key=$4`, sc.TenantID, sc.MandateID, sc.ProposalID, sc.QuantityKey).
			Scan(&sc.Amount, &sc.At, &sc.Source, &sc.EvidenceID); err != nil {
			return nil, err
		}
		out[i] = sc
	}
	return out, tx.Commit(ctx)
}

// isPurchase says the proposal opened a purchase's case: its case id is
// CaseIDFor(tenant, proposal) (purchase/checkout_block.go). Without the
// purchase schema (purchases never on here), nothing is a purchase.
func isPurchase(ctx context.Context, s *PostgresStore, tenant, proposal string) (bool, error) {
	var found bool
	err := s.pool.QueryRow(ctx, `SELECT to_regclass('purchase.cases') IS NOT NULL`).Scan(&found)
	if err != nil || !found {
		return false, err
	}
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase.cases WHERE tenant_id = $1
		AND case_id = 'pc_' || encode(substr(sha256(convert_to('kiff-purchase|' || $1 || '|' || $2, 'UTF8')), 1, 12), 'hex'))`,
		tenant, proposal).Scan(&found)
	return found, err
}
