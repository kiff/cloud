package purchase

import (
	"context"
	"errors"

	"github.com/kiff/cloud/api/internal/mandate"
)

// ErrNoCardTx: the Card's decision ran without a Postgres transaction to
// decide its case in, so the decision is rolled back and nothing is bought.
var ErrNoCardTx = errors.New("purchase: no Card transaction to decide the case in")

// CardAlong is the step a case decided within its Card's limits takes in
// the Card's own transaction (mandate.Request.Along), with the Card's
// decision, before it commits. Drawn on the Card, the case is approved
// (DecideTx, by the Card's limits); refused, or allowed with nothing drawn,
// it is ended (RefuseTx), so no approval finds it held afterwards; held for
// an exception, it stays held. A case another request already decided is
// left as it is. approved runs once the case is approved in the
// transaction. Every write is on the Card's transaction, never the pool, so
// the case and the Card's ledger commit together or not at all.
func (s *Store) CardAlong(c Case, digest string, limits Limits, approved func()) func(context.Context, mandate.CardTx, mandate.Decision) error {
	return func(ctx context.Context, tx mandate.CardTx, d mandate.Decision) error {
		pt, ok := tx.(mandate.PgxCardTx)
		if !ok {
			return ErrNoCardTx
		}
		switch {
		case d.Allowed() && d.Consumed:
			if err := s.DecideTx(ctx, pt.PgxTx(), c.Tenant, c.CaseID, c.Version, digest,
				Decision{By: ByCardLimits, Card: c.Card, Limits: limits}); err != nil {
				return err
			}
			if approved != nil {
				approved()
			}
		case d.ExceptionID == "":
			if err := s.RefuseTx(ctx, pt.PgxTx(), c.Tenant, c.CaseID, c.Version, digest); err != nil && !errors.Is(err, ErrNotHeld) {
				return err
			}
		}
		return nil
	}
}
