package purchase

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// StoppedByOwner is why a Card's buying is paused when its owner stopped it from buying by itself.
const StoppedByOwner = "owner"

// tellWithin is how long KIFF keeps trying to tell an account of a purchase its Card decided.
const tellWithin = 24 * time.Hour

// Bought is a purchase a Card decided and the bank said yes to: what its account is told of it.
type Bought struct {
	Tenant, CaseID      string
	Version             int
	Agent, CardID, Site string
	Amount              int64
	Currency            string
	Test                bool
}

// Untold are the purchases Cards decided that their accounts weren't told of yet.
func (s *Store) Untold(ctx context.Context) ([]Bought, error) {
	rows, err := s.Pool.Query(ctx, `SELECT tenant_id, case_id, version, coalesce(body->>'agent', ''), card_id, coalesce(body->'merchant'->>'site', ''), authorized, currency, NOT livemode
		FROM purchase.cases WHERE told_at IS NULL AND approved_once AND decided->>'decided_by' = $1 AND decided_at > $2 ORDER BY decided_at LIMIT 100`,
		ByCardLimits, s.now().Add(-tellWithin))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Bought])
}

// Told keeps that b's account was told of it.
func (s *Store) Told(ctx context.Context, b Bought) error {
	_, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET told_at = $4 WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, b.Tenant, b.CaseID, b.Version, s.now())
	return err
}

// StopAlone has a Card buy nothing by itself: every purchase asks from now on, and one decided and not yet paid isn't paid. A
// Card already paused stays so for its own reason.
func (s *Store) StopAlone(ctx context.Context, tenant, cardID string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO purchase.paused (tenant_id, card_id, reason, case_id, at) VALUES ($1, $2, $3, '', $4) ON CONFLICT DO NOTHING`,
		tenant, cardID, StoppedByOwner, s.now())
	return err
}

// StartAlone ends its owner's own stop, and no other pause.
func (s *Store) StartAlone(ctx context.Context, tenant, cardID string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM purchase.paused WHERE tenant_id = $1 AND card_id = $2 AND reason = $3`, tenant, cardID, StoppedByOwner)
	return err
}
