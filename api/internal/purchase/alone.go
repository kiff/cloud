package purchase

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Ceiling is KIFF's own stop on what Cards decide by themselves in one UTC day, an account's and everybody's, in Currency's
// minor units. Past it a purchase asks its owner, and is never refused. It stands over what the owner signed, as a stop on what
// a fault of ours could cost before anybody saw it.
type Ceiling struct {
	Currency     string
	Account, All int64
}

// underCeiling is nil while c fits what's left of the day. What a Card decided counts until it can't be charged any more
// (reserved is 0 then). A purchase in another currency can't be counted against it, so it asks.
func (s *Store) underCeiling(ctx context.Context, q Querier, c Case, now time.Time) error {
	k := s.Ceiling
	if k.Account <= 0 || k.All <= 0 {
		return fmt.Errorf("%w: KIFF lets no Card buy by itself here", ErrOutsideLimits)
	}
	if c.Currency != k.Currency {
		return fmt.Errorf("%w: KIFF counts what Cards buy by themselves in %s", ErrOutsideLimits, k.Currency)
	}
	var own, all int64
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(reserved) FILTER (WHERE tenant_id = $1), 0)::bigint, coalesce(sum(reserved), 0)::bigint
		FROM purchase.cases WHERE decided_at >= $2 AND currency = $3 AND decided->>'decided_by' = 'card_limits'`,
		c.Tenant, now.UTC().Truncate(24*time.Hour), k.Currency).Scan(&own, &all); err != nil {
		return err
	}
	if own+c.Price.Max > k.Account || all+c.Price.Max > k.All {
		return fmt.Errorf("%w: past KIFF's own stop for the day", ErrOutsideLimits)
	}
	return nil
}

// boughtFromBefore is nil where the account has bought from c's shop before: its owner approved that purchase themselves, and
// the bank says it was charged. What kind of shop a checkout is isn't known before the bank is asked, so the first purchase at
// each new one asks. A shop is its host as KIFF kept it, and never a name; one bought from on test money is known there alone.
func (s *Store) boughtFromBefore(ctx context.Context, q Querier, c Case) error {
	site := strings.ToLower(strings.TrimSpace(c.Merchant.Site))
	var known bool
	if err := q.QueryRow(ctx, `SELECT $2 <> '' AND EXISTS (SELECT 1 FROM purchase.cases k
		JOIN purchase.card_events e ON e.tenant_id = k.tenant_id AND e.case_id = k.case_id AND e.version = k.version
		WHERE k.tenant_id = $1 AND lower(k.body->'merchant'->>'site') = $2 AND k.livemode = $3 AND k.state = 'done' AND k.approved_once
		  AND k.decided->>'decided_by' = 'owner' AND e.kind = 'capture' AND e.amount > 0)`, c.Tenant, site, s.Live).Scan(&known); err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("%w: the first purchase at this shop is its owner's", ErrOutsideLimits)
	}
	return nil
}
