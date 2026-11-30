package purchase

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// NothingMoved reports whether a purchase's case has ended with no money able
// to move: its latest version ended refused, expired or not bought (never
// superseded alone: a newer version may be open), no version was ever issued
// a card (with no card, no issuer charge or force capture exists), and no
// version has an authorization or a card event. It reads every version under
// a share lock, so a version can't change while it's read. ended is the latest
// version's state and why, for the release's evidence.
func (s *Store) NothingMoved(ctx context.Context, tenant, caseID string) (ended string, version int, ok bool, err error) {
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT version, state, ended, issued_card FROM purchase.cases
			WHERE tenant_id = $1 AND case_id = $2 ORDER BY version FOR SHARE`, tenant, caseID)
		if err != nil {
			return err
		}
		var latest, latestEnded string
		n, card := 0, false
		for rows.Next() {
			var v int
			var state, why, issued string
			if err := rows.Scan(&v, &state, &why, &issued); err != nil {
				rows.Close()
				return err
			}
			n++
			version, latest, latestEnded = v, state, why
			if issued != "" {
				card = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if n == 0 || card {
			return nil
		}
		switch latest {
		case StateRefused, StateExpired, StateNotBought:
		default:
			return nil
		}
		var money bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase.authorizations WHERE tenant_id = $1 AND case_id = $2)
			OR EXISTS (SELECT 1 FROM purchase.card_events WHERE tenant_id = $1 AND case_id = $2)`, tenant, caseID).Scan(&money); err != nil {
			return err
		}
		if money {
			return nil
		}
		ended, ok = fmt.Sprintf("%s (%s)", latest, latestEnded), true
		return nil
	})
	return ended, version, ok, err
}
