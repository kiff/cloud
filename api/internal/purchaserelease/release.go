// Package purchaserelease gives a Card back the room a purchase drew when
// KIFF's own records prove no money moved (design/purchase-draw-release.md):
// the case ended (refused, expired, not bought) with no card ever issued and
// nothing on its settlement. Only this sweep releases, from KIFF's records;
// there is no endpoint, and a taf, planque or the shop can't ask for one.
package purchaserelease

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
)

// Lookback is how far back the sweep looks for a purchase's draws: a case
// lives at most a day, and a release only counts in its draw's own window.
const Lookback = 48 * time.Hour

// PerCount bounds the releases a Card gets from purchases in a day: this many
// times its largest count limit. A Card with no count limit gets none: its
// money totals over-count, as before, and its owner answers each attempt.
const PerCount = 3

// Cards is the Card side: a Card's terms (for the cap) and the release ledger.
type Cards interface {
	List(ctx context.Context, tenantID string) ([]mandate.Mandate, error)
	ReleaseEffectsChecked(ctx context.Context, e mandate.NoEffectEvidence, check func(context.Context, pgx.Tx) (bool, error)) ([]mandate.EffectRelease, error)
}

// Sweep finds the draws of purchases whose case ended with nothing moved and
// releases them.
type Sweep struct {
	Pool      *pgxpool.Pool
	Purchases *purchase.Store
	Cards     Cards
	Now       func() time.Time
	// beforeRecheck runs inside the release's transaction, before the case
	// is read again: tests change the case there.
	beforeRecheck func()
}

type drawn struct{ tenant, proposal, subject, action, caseID string }

// Run releases what it can and says how many proposals it released. A read
// that fails stops nothing but that proposal: it's tried again next sweep.
func (s Sweep) Run(ctx context.Context) (int, error) {
	now := s.now()
	// A purchase's case id is CaseIDFor(tenant, the pay's proposal): the
	// draw's own proposal finds its case.
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT d.tenant_id, d.proposal_id, d.subject, COALESCE(d.action, ''), c.case_id
		FROM cloud_meta.mandate_draws d
		JOIN purchase.cases c ON c.tenant_id = d.tenant_id
		 AND c.case_id = 'pc_' || encode(substr(sha256(convert_to('kiff-purchase|' || d.tenant_id || '|' || d.proposal_id, 'UTF8')), 1, 12), 'hex')
		WHERE d.drawn_at >= $1
		  AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_effect_releases r WHERE r.tenant_id = d.tenant_id AND r.proposal_id = d.proposal_id)`,
		now.Add(-Lookback))
	if err != nil {
		return 0, err
	}
	var found []drawn
	for rows.Next() {
		var d drawn
		if err := rows.Scan(&d.tenant, &d.proposal, &d.subject, &d.action, &d.caseID); err != nil {
			rows.Close()
			return 0, err
		}
		found = append(found, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	released := 0
	var first error
	for _, d := range found {
		ok, err := s.release(ctx, d, now)
		if err != nil && first == nil {
			first = err
		}
		if ok {
			released++
		}
	}
	return released, first
}

func (s Sweep) release(ctx context.Context, d drawn, now time.Time) (bool, error) {
	ended, version, ok, err := s.Purchases.NothingMoved(ctx, d.tenant, d.caseID)
	if err != nil || !ok {
		return false, err
	}
	within, err := s.withinCap(ctx, d, now)
	if err != nil || !within {
		return false, err
	}
	// The release's own transaction reads the case again, locked: the same
	// latest version, still ended with nothing moved, or nothing is written.
	rs, err := s.Cards.ReleaseEffectsChecked(ctx, mandate.PurchaseNothingMoved(d.tenant, d.proposal, d.subject, d.action,
		fmt.Sprintf("%s@v%d", d.caseID, version), "nothing was bought: "+ended, now),
		func(ctx context.Context, tx pgx.Tx) (bool, error) {
			if s.beforeRecheck != nil {
				s.beforeRecheck()
			}
			return purchase.StillNothingMoved(ctx, tx, d.tenant, d.caseID, version)
		})
	if err != nil {
		return false, err
	}
	return len(rs) > 0, nil
}

// withinCap says each Card this proposal drew on has room for one more release
// from purchases today: fewer than PerCount × its largest count limit in the
// last 24 hours. Any Card at its cap keeps the whole proposal's draw.
func (s Sweep) withinCap(ctx context.Context, d drawn, now time.Time) (bool, error) {
	cards, err := s.Cards.List(ctx, d.tenant)
	if err != nil {
		return false, err
	}
	byID := map[string]mandate.Mandate{}
	for _, m := range cards {
		byID[m.ID] = m
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT mandate_id FROM cloud_meta.mandate_draws WHERE tenant_id = $1 AND proposal_id = $2`, d.tenant, d.proposal)
	if err != nil {
		return false, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return false, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, id := range ids {
		var most int64
		for _, a := range byID[id].Aggregates {
			if a.Quantity.Kind == mandate.KindCount && a.Limit > most {
				most = a.Limit
			}
		}
		var used int64
		if err := s.Pool.QueryRow(ctx, `SELECT COUNT(DISTINCT proposal_id) FROM cloud_meta.mandate_effect_releases
			WHERE tenant_id = $1 AND mandate_id = $2 AND source = $3 AND recorded_at > $4`,
			d.tenant, id, mandate.SourcePurchaseNothingMoved, now.Add(-24*time.Hour)).Scan(&used); err != nil {
			return false, err
		}
		if used >= PerCount*most {
			return false, nil
		}
	}
	return len(ids) > 0, nil
}

func (s Sweep) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
