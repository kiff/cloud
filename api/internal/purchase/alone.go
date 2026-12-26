package purchase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kiff/cloud/contract"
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

// ErrUnsettled is a purchase of what a pay with no known end may have bought already.
var ErrUnsettled = errors.New("purchase: an earlier purchase of the same things there has no known end")

// Unsettled is a pay that was begun for the same things as a case, and that nobody has yet said was ordered or wasn't. Call is the
// call it was made by; Asks says that KIFF has stopped waiting to hear of it by itself, so its owner is the one to say.
type Unsettled struct {
	Call string
	Asks bool
}

// UnsettledBefore is the newest pay with no known end for the same things as c at c's shop, or nil. It may be a purchase made, so
// another of the same waits for word of it, however long ago it was: time says nothing. The same things are the same names, as
// many times, whatever they cost now, whatever address the shop gives this cart, and whichever Card or agent bought them.
func (s *Store) UnsettledBefore(ctx context.Context, c Case) (*Unsettled, error) {
	return s.unsettledBefore(ctx, s.Pool, c)
}

func (s *Store) unsettledBefore(ctx context.Context, q Querier, c Case) (*Unsettled, error) {
	type thing struct {
		Name     string `json:"name"`
		Quantity int    `json:"quantity"`
	}
	things := make([]thing, 0, len(c.Lines))
	for _, l := range c.Lines {
		things = append(things, thing{l.Name, l.Quantity})
	}
	asked, err := json.Marshal(things)
	if err != nil {
		return nil, err
	}
	var u Unsettled
	err = q.QueryRow(ctx, `SELECT k.lease_holder, k.state = 'unknown' FROM purchase.cases k
		WHERE k.tenant_id = $1 AND lower(k.body->'merchant'->>'site') = $2 AND k.livemode = $3 AND k.state IN ('executing', 'unknown') AND k.updated_at > now() - interval '24 hours' AND k.case_id <> $4
		  AND (SELECT jsonb_agg(jsonb_build_object('name', l->'name', 'quantity', l->'quantity') ORDER BY l->>'name', l->>'quantity') FROM jsonb_array_elements(k.body->'lines') l)
		    = (SELECT jsonb_agg(l ORDER BY l->>'name', l->>'quantity') FROM jsonb_array_elements($5::jsonb) l)
		ORDER BY k.state = 'executing' DESC, k.updated_at DESC, k.case_id LIMIT 1`,
		c.Tenant, strings.ToLower(strings.TrimSpace(c.Merchant.Site)), s.Live, c.CaseID, string(asked)).Scan(&u.Call, &u.Asks)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// OwnerSaid settles the pay made by call, whose end KIFF never learned, by its owner's word (Reconcile): ordered, or not. One that
// no purchase was paid by, or that's settled already, is left as it is.
func (s *Store) OwnerSaid(ctx context.Context, tenant, call string, ordered bool) error {
	var caseID string
	var version int
	err := s.Pool.QueryRow(ctx, `SELECT case_id, version FROM purchase.cases WHERE tenant_id = $1 AND lease_holder = $2 AND lease_holder <> '' AND state = 'unknown'`, tenant, call).Scan(&caseID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.Reconcile(ctx, tenant, caseID, version, ordered); err != nil && !errors.Is(err, ErrNotUnknown) {
		return err
	}
	return nil
}

// Paid is what a pay with no known end was for, as its owner is asked about it.
type Paid struct {
	Shop, Currency string
	Total          int64
}

// PaidWithNoEnd is each of the account's pays whose end KIFF never learned, by the call that made it.
func (s *Store) PaidWithNoEnd(ctx context.Context, tenant string) (map[string]Paid, error) {
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT to_regclass('purchase.cases') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT lease_holder, coalesce(nullif(body->'merchant'->>'name', ''), body->'merchant'->>'site', ''), currency, coalesce((body->'price'->>'total')::bigint, 0)
		FROM purchase.cases WHERE tenant_id = $1 AND state = 'unknown' AND lease_holder <> '' ORDER BY updated_at DESC LIMIT 100`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Paid{}
	for rows.Next() {
		var call string
		var p Paid
		if err := rows.Scan(&call, &p.Shop, &p.Currency, &p.Total); err != nil {
			return nil, err
		}
		out[call] = p
	}
	return out, rows.Err()
}

// SettledFor is how long a person's word that a pay ordered nothing is told to the connection server: as long as it keeps the
// question of a purchase, and what it holds back beside one.
const SettledFor = 7 * 24 * time.Hour

// NotOrdered are the calls of the account's pays that their person said ordered nothing (OwnerSaid), in the last SettledFor.
func (s *Store) NotOrdered(ctx context.Context, tenant string) ([]contract.SettledPay, error) {
	rows, err := s.Pool.Query(ctx, `SELECT proposal_id FROM cloud_meta.happened_answers
		WHERE tenant_id = $1 AND NOT happened AND answered_at > $2 ORDER BY answered_at DESC LIMIT 100`, tenant, s.now().Add(-SettledFor))
	if err != nil {
		return nil, err
	}
	calls, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(calls) == 0 {
		return nil, err
	}
	cases := make([]string, len(calls))
	for i, call := range calls {
		cases[i] = CaseIDFor(tenant, call)
	}
	states, err := s.States(ctx, tenant, cases)
	if err != nil {
		return nil, err
	}
	var out []contract.SettledPay
	for i, call := range calls {
		// A call that no purchase was paid by isn't a pay, and one that was ordered after all isn't said not to be.
		if state, ok := states[cases[i]]; ok && state != StateDone && state != StateUnknown && state != StateExecuting {
			out = append(out, contract.SettledPay{Op: call, Outcome: contract.PayNotOrdered})
		}
	}
	return out, nil
}
