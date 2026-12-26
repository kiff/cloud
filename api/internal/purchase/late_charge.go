package purchase

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// CaseCharges reads what was taken for cases that were over with nothing bought. Store is one (LateCharges).
type CaseCharges interface {
	LateCharges(ctx context.Context, tenant string, caseIDs []string) (map[string]Paid, error)
}

// LateCharges is, for each of caseIDs that KIFF has as not bought, what stands taken for it: its captures less its refunds. A case
// with nothing taken, or all of it given back, isn't there, nor is one that was bought or whose end isn't known.
func (s *Store) LateCharges(ctx context.Context, tenant string, caseIDs []string) (map[string]Paid, error) {
	out := map[string]Paid{}
	if s == nil || s.Pool == nil || len(caseIDs) == 0 {
		return out, nil
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT to_regclass('purchase.cases') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return out, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT ON (c.case_id) c.case_id, c.state, coalesce(c.body->'merchant'->>'name', ''), c.currency,
			(SELECT coalesce(sum(CASE e.kind WHEN 'capture' THEN e.amount ELSE -e.amount END), 0) FROM purchase.card_events e WHERE e.tenant_id = c.tenant_id AND e.case_id = c.case_id)::bigint
		FROM purchase.cases c WHERE c.tenant_id = $1 AND c.case_id = ANY($2) ORDER BY c.case_id, c.version DESC`, tenant, caseIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		var p Paid
		if err := rows.Scan(&id, &state, &p.Shop, &p.Currency, &p.Total); err != nil {
			return nil, err
		}
		if notBought(state) && p.Total > 0 {
			out[id] = p
		}
	}
	return out, rows.Err()
}

// charged adds to found what was taken for each pay that ended with nothing bought: by its case, or refused before it left. If it
// can't be read, it's an error, never a pay that says nothing was taken.
func (p PayOutcomes) charged(ctx context.Context, tenantID string, found map[string]tooloutcome.Outcome) error {
	reads, ok := p.Cases.(CaseCharges)
	if !ok {
		return nil
	}
	var over []string
	for id, o := range found {
		if o.Status == tooloutcome.RefusedByTool && (o.RefusedBy == RefusedByPurchase || o.RefusedBy == "connection") {
			over = append(over, id)
		}
	}
	if len(over) == 0 {
		return nil
	}
	caseOf, err := p.casesOf(ctx, tenantID, over)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(over))
	for _, id := range over {
		ids = append(ids, caseOf[id])
	}
	took, err := reads.LateCharges(ctx, tenantID, ids)
	if err != nil {
		return err
	}
	for _, id := range over {
		if c, ok := took[caseOf[id]]; ok && Exponent(c.Currency) >= 0 {
			o := found[id]
			o.Charged = &tooloutcome.Charge{Amount: c.Total, Scale: Exponent(c.Currency), Currency: c.Currency, Shop: c.Shop}
			found[id] = o
		}
	}
	return nil
}

// A pause's end refused.
var (
	// ErrNotPaused: that Card's buying isn't paused, or its owner stopped it themselves, which its Card signed again ends.
	ErrNotPaused = errors.New("purchase: that Card's buying isn't paused by a charge")
	// ErrUnseen: a charge came that the person hasn't read.
	ErrUnseen = errors.New("purchase: another charge came since")
)

// ResumeSeen lifts the pause that charges put on a Card's buying (or the account's, AllCards), once its person has read every one
// of them: seen are the ones they were shown. One that came since keeps the pause.
func (s *Store) ResumeSeen(ctx context.Context, tenant, card string, seen []string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockPauses(ctx, tx, tenant); err != nil {
			return err
		}
		var reason string
		err := tx.QueryRow(ctx, `SELECT reason FROM purchase.paused WHERE tenant_id = $1 AND card_id = $2`, tenant, card).Scan(&reason)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && reason == StoppedByOwner {
			return ErrNotPaused
		}
		if err != nil {
			return err
		}
		var unseen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase.card_exceptions WHERE tenant_id = $1 AND card_id = $2 AND resumed_at IS NULL AND NOT event_id = ANY($3))`,
			tenant, card, append([]string{}, seen...)).Scan(&unseen); err != nil {
			return err
		} else if unseen {
			return ErrUnseen
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase.paused WHERE tenant_id = $1 AND card_id = $2`, tenant, card); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE purchase.card_exceptions SET resumed_at = $3 WHERE tenant_id = $1 AND card_id = $2 AND resumed_at IS NULL`, tenant, card, s.now())
		return err
	})
}

// UntoldCharge is a charge as the mail that tells its account of it has it. Test is that its purchase was on test money.
type UntoldCharge struct {
	Tenant string
	CardException
	Test bool
}

// UntoldCharges are the charges after a purchase's end, or tied to none, that their accounts weren't told of yet.
func (s *Store) UntoldCharges(ctx context.Context) ([]UntoldCharge, error) {
	rows, err := s.Pool.Query(ctx, `SELECT x.tenant_id, x.event_id, x.code, x.card_id, x.case_id, x.agent, x.merchant_name, x.amount, x.currency, x.at,
			EXISTS (SELECT 1 FROM purchase.cases c WHERE c.tenant_id = x.tenant_id AND c.case_id = x.case_id AND NOT c.livemode)
		FROM purchase.card_exceptions x WHERE x.told_at IS NULL AND x.at > $1 ORDER BY x.at LIMIT 100`, s.now().Add(-tellWithin))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UntoldCharge
	for rows.Next() {
		var c UntoldCharge
		if err := rows.Scan(&c.Tenant, &c.ID, &c.Code, &c.Card, &c.Case, &c.Agent, &c.Merchant, &c.Amount, &c.Currency, &c.At, &c.Test); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ToldCharge keeps that c's account was told of it.
func (s *Store) ToldCharge(ctx context.Context, c UntoldCharge) error {
	_, err := s.Pool.Exec(ctx, `UPDATE purchase.card_exceptions SET told_at = $3 WHERE tenant_id = $1 AND event_id = $2`, c.Tenant, c.ID, s.now())
	return err
}

// NeverTold are the charges whose accounts couldn't be told in all of tellWithin, each answered once: nobody tries them again,
// so whoever runs KIFF has to know.
func (s *Store) NeverTold(ctx context.Context) ([]UntoldCharge, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE purchase.card_exceptions SET told_at = 'infinity' WHERE told_at IS NULL AND at <= $1 RETURNING tenant_id, event_id, code`, s.now().Add(-tellWithin))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UntoldCharge
	for rows.Next() {
		var c UntoldCharge
		if err := rows.Scan(&c.Tenant, &c.ID, &c.Code); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
