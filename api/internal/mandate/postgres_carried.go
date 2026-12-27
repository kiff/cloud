package mandate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// holdersCards are the ids of the Cards in force, or to come, of ms' holders, as they stand and as ms name them: a call of theirs
// holds the lock of each, so whoever holds them too reads every call that was let go, and the next one is decided by what's written.
func holdersCards(ctx context.Context, q querier, tenantID string, ms []Mandate) (holders, ids []string, err error) {
	holders = holdersOfAll(ms)
	for _, m := range ms {
		had, err := holdersOf(ctx, q, tenantID, m.ID)
		if err != nil {
			return nil, nil, err
		}
		holders = append(holders, had...)
	}
	slices.Sort(holders)
	holders = slices.Compact(holders)
	rows, err := q.Query(ctx, `SELECT id FROM cloud_meta.mandates WHERE tenant_id = $1 AND revoked_at IS NULL AND archived_at IS NULL
		AND (subject = ANY($2) OR id IN (SELECT h.mandate_id FROM cloud_meta.mandate_holders h WHERE h.tenant_id = $1 AND h.subject = ANY($2)))`, tenantID, holders)
	if err != nil {
		return nil, nil, fmt.Errorf("read the holders' cards: %w", err)
	}
	ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, nil, fmt.Errorf("read the holders' cards: %w", err)
	}
	return holders, ids, nil
}

// countedBy is the Cards that holders' calls left a line on, those that have ended among them, and those lines: inside the longest
// window of ms, and every one where a total of theirs has no time in it, but then only on a Card that has such a total itself.
func countedBy(ctx context.Context, q querier, tenantID string, ms []Mandate, holders []string, at time.Time) (was []Mandate, lines []CountedLine, err error) {
	since, all, err := earliest(ms, at)
	if err != nil {
		return nil, nil, err
	}
	if len(holders) == 0 || !all && !since.Before(at) {
		return nil, nil, nil
	}
	rows, err := q.Query(ctx, `SELECT d.mandate_id, d.proposal_id, d.quantity_key, d.amount, d.drawn_at, COALESCE(d.action, ''), COALESCE(d.entity_id, ''), d.subject,
			d.measure, d.accounting_version, r.amount, r.recorded_at, r.source, r.evidence_id, r.reason, s.amount, s.recorded_at, s.source, s.evidence_id
		FROM cloud_meta.mandate_draws d
		LEFT JOIN cloud_meta.mandate_effect_releases r ON (r.tenant_id, r.mandate_id, r.proposal_id, r.quantity_key) = (d.tenant_id, d.mandate_id, d.proposal_id, d.quantity_key)
		LEFT JOIN cloud_meta.mandate_effect_surcharges s ON (s.tenant_id, s.mandate_id, s.proposal_id, s.quantity_key) = (d.tenant_id, d.mandate_id, d.proposal_id, d.quantity_key)
		WHERE d.tenant_id = $1 AND d.subject = ANY($2)
		  AND (d.drawn_at >= $3 OR $4 AND EXISTS (SELECT 1 FROM cloud_meta.mandates m, jsonb_array_elements(m.aggregates) a
		       WHERE m.tenant_id = d.tenant_id AND m.id = d.mandate_id AND a->>'Window' = 'lifetime'))`, tenantID, holders, since.UTC(), all)
	if err != nil {
		return nil, nil, fmt.Errorf("read what was counted: %w", err)
	}
	defer rows.Close()
	on := map[string]bool{}
	for rows.Next() {
		l := CountedLine{Draw: Draw{TenantID: tenantID}}
		var back, more *int64
		var backAt, moreAt *time.Time
		var backSource, backEvidence, backReason, moreSource, moreEvidence *string
		if err := rows.Scan(&l.MandateID, &l.ProposalID, &l.QuantityKey, &l.Amount, &l.DrawnAt, &l.Action, &l.EntityID, &l.Subject, &l.Measure, &l.AccountingVersion,
			&back, &backAt, &backSource, &backEvidence, &backReason, &more, &moreAt, &moreSource, &moreEvidence); err != nil {
			return nil, nil, fmt.Errorf("read what was counted: %w", err)
		}
		if back != nil {
			l.Release = &EffectRelease{TenantID: tenantID, MandateID: l.MandateID, ProposalID: l.ProposalID, QuantityKey: l.QuantityKey, Amount: *back,
				At: *backAt, Source: *backSource, EvidenceID: *backEvidence, Reason: *backReason}
		}
		if more != nil {
			l.Surcharge = &EffectSurcharge{TenantID: tenantID, MandateID: l.MandateID, ProposalID: l.ProposalID, QuantityKey: l.QuantityKey, Amount: *more,
				At: *moreAt, Source: *moreSource, EvidenceID: *moreEvidence}
		}
		on[l.MandateID] = true
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read what was counted: %w", err)
	}
	for _, m := range ms {
		on[m.ID] = true
	}
	ids := make([]string, 0, len(on))
	for id := range on {
		ids = append(ids, id)
	}
	cards, err := q.Query(ctx, mandateColumns+` FROM cloud_meta.mandates WHERE tenant_id = $1 AND id = ANY($2)`, tenantID, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("read what was counted: %w", err)
	}
	if was, err = scanMandates(cards); err != nil {
		return nil, nil, fmt.Errorf("read what was counted: %w", err)
	}
	return was, lines, nil
}

// carry writes on tx what the totals of the Cards ids begin with. They're read back as they were just written, and was and lines
// are from before that, under the same locks.
func carry(ctx context.Context, tx pgx.Tx, tenantID string, ids []string, was []Mandate, lines []CountedLine, at time.Time) error {
	if len(lines) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, mandateColumns+` FROM cloud_meta.mandates WHERE tenant_id = $1 AND id = ANY($2) ORDER BY id`, tenantID, ids)
	if err != nil {
		return fmt.Errorf("read the cards written: %w", err)
	}
	ms, err := scanMandates(rows)
	if err != nil {
		return err
	}
	b := &pgx.Batch{}
	for _, m := range ms {
		more, _, err := carried(m, was, lines, at)
		if err != nil {
			return err
		}
		for _, l := range more {
			terms, err := json.Marshal(l.ChargedLimits)
			if err != nil {
				return fmt.Errorf("encode carried terms: %w", err)
			}
			b.Queue(drawUpsertSQL, l.TenantID, l.MandateID, l.ProposalID, l.QuantityKey, l.Amount, l.DrawnAt.UTC(),
				l.Action, l.EntityID, l.Subject, l.Measure, l.AccountingVersion, l.Window, nullTime(l.WindowStart), terms)
			if r := l.Release; r != nil {
				limits, err := json.Marshal(r.ChargedLimits)
				if err != nil {
					return fmt.Errorf("encode carried release: %w", err)
				}
				b.Queue(`INSERT INTO cloud_meta.mandate_effect_releases (tenant_id, mandate_id, proposal_id, quantity_key, amount, recorded_at, source, evidence_id, reason, charged_limits)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, r.TenantID, r.MandateID, r.ProposalID, r.QuantityKey, r.Amount, r.At, r.Source, r.EvidenceID, r.Reason, limits)
			}
			if s := l.Surcharge; s != nil {
				b.Queue(`INSERT INTO cloud_meta.mandate_effect_surcharges (tenant_id, mandate_id, proposal_id, quantity_key, amount, recorded_at, source, evidence_id)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, s.TenantID, s.MandateID, s.ProposalID, s.QuantityKey, s.Amount, s.At, s.Source, s.EvidenceID)
			}
		}
	}
	if b.Len() == 0 {
		return nil
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("write what was counted: %w", err)
	}
	return nil
}

// Beginnings is what each total of ms would begin with, read with no lock: what's shown before a yes, which reads it again.
func (s *PostgresStore) Beginnings(ctx context.Context, tenantID string, ms []Mandate, at time.Time) (map[string][]Beginning, error) {
	holders, _, err := holdersCards(ctx, s.pool, tenantID, ms)
	if err != nil {
		return nil, err
	}
	was, lines, err := countedBy(ctx, s.pool, tenantID, ms, holders, at)
	if err != nil {
		return nil, err
	}
	return beginnings(ms, was, lines, at)
}
