package purchase

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/pgschema"

	"github.com/kiff/cloud/contract"
)

//go:embed sql/purchase.sql
var schemaSQL string

// ApplySchema creates the purchase tables.
func ApplySchema(ctx context.Context, pool *pgxpool.Pool) error {
	return pgschema.Apply(ctx, pool, "purchase/purchase", schemaSQL)
}

// Store keeps cases, their room and their authorizations in Postgres.
type Store struct {
	Pool *pgxpool.Pool
	Now  func() time.Time
	// Live is the mode purchases run in: false is the test phase (the
	// issuer's test mode, KIFF_PURCHASES_LIVE unset), where every case is
	// opened as a test one and an issuer event in live mode is refused.
	Live bool
	// Paused says purchases are switched off (a kill switch, or the
	// switches unread): the live authorization declines every card while
	// it says so. Nil: never paused.
	Paused func(context.Context) bool
	// Stands is asked of a purchase its Card decided when the bank asks
	// (CardStands). Nil: none such is paid.
	Stands *CardStands
	// Ceiling is KIFF's own stop on what Cards decide in a day. Zero: they
	// decide nothing, and every purchase asks.
	Ceiling Ceiling
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// The errors a decision, a lease or a reconciliation answers with.
var (
	ErrNoCase        = errors.New("purchase: no such case version")
	ErrStale         = errors.New("purchase: the answer is for another version or digest")
	ErrNotHeld       = errors.New("purchase: the case isn't waiting for a decision")
	ErrRoomTaken     = errors.New("purchase: another purchase used this room")
	ErrOutsideLimits = errors.New("purchase: outside the Card's limits")
	// ErrOverCard is a purchase over a limit of the Card itself: the
	// per-purchase limit, the purchases an hour or a day, or the day's
	// amount. No decision lets it through, the owner's included: the owner
	// widens the Card to allow it. Its message says which limit.
	ErrOverCard   = errors.New("purchase: over the Card's limit")
	ErrNotUnknown = errors.New("purchase: the case's outcome isn't unknown")
	ErrNonceTaken = errors.New("purchase: another pay already used this checkout's read")
)

// nonceKept is how long a taken nonce is kept: long past its block's 15
// minutes, so it can't come back while the block could.
const nonceKept = 24 * time.Hour

// TakeNonce takes a v2 block's nonce for the pay op at its release: the
// first time, or again for the same op (a retry shows its block again).
// Another op's is ErrNonceTaken.
func (s *Store) TakeNonce(ctx context.Context, tenant, nonce, op string) error {
	var holder string
	// The no-op update returns the holder under the row's lock, so a call
	// racing another one for the same nonce reads who took it, never no row.
	err := s.Pool.QueryRow(ctx, `INSERT INTO purchase.checkout_nonces (tenant_id, nonce, op, at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, nonce) DO UPDATE SET op = purchase.checkout_nonces.op RETURNING op`,
		tenant, nonce, op, s.now()).Scan(&holder)
	if err != nil {
		return err
	}
	if holder != op {
		return ErrNonceTaken
	}
	return nil
}

// Decision is how a case is decided: by the owner's signature, or by KIFF
// within the Card's limits. Limits are the Card's at that moment.
type Decision struct {
	By           string `json:"decided_by"`
	Signature    string `json:"signature,omitempty"`
	ApproverRole string `json:"approver_role,omitempty"`
	// Approver is who decided (their KIFF subject), and Method how:
	// device_biometric or security_key. The receipt says both.
	Approver string  `json:"approver,omitempty"`
	Method   string  `json:"method,omitempty"`
	Card     CardRef `json:"card"`
	Limits   Limits  `json:"limits"`
}

// Decided by.
const (
	ByOwner      = "owner"
	ByCardLimits = "card_limits"
)

// Limits are a Card's purchase limits; zero is none. PerDay is the Card's
// room for a day in the case's currency, kept for either decision. A day is
// the Card's calendar day in its time zone (Location, an IANA name; "" or
// one the time zone database doesn't know is UTC), as every other day on a
// Card is.
type Limits struct {
	PerPurchase  int64 `json:"per_purchase,omitempty"`
	PerDay       int64 `json:"per_day,omitempty"`
	PerWeek      int64 `json:"per_week,omitempty"`
	PerMonth     int64 `json:"per_month,omitempty"`
	PerHourCount int   `json:"purchases_per_hour,omitempty"`
	PerDayCount  int   `json:"purchases_per_day,omitempty"`
	// AloneUpTo is the most a purchase may charge for the Card to decide it.
	// With it, the totals and the counts bound what the Card decides, and past
	// one its owner is asked; without it, past one a purchase is refused.
	AloneUpTo  int64    `json:"alone_up_to,omitempty"`
	Categories []string `json:"categories,omitempty"`
	// Shops are the shops the rule names: a purchase at any other asks. None names no shop.
	Shops []string
	Location   string   `json:"location,omitempty"`
	// Before are the Cards that ended before this one and bought as it does (mandate.BoughtBefore): what they bought counts here too.
	Before []string `json:"before,omitempty"`
}

// After is l with what the Cards of ids bought counted too.
func (l Limits) After(ids []string) Limits {
	l.Before = ids
	return l
}

// counted are the Cards whose purchases count toward l, on the Card card.
func (l Limits) counted(card string) []string { return append([]string{card}, l.Before...) }

// In is l with its days in the time zone named loc.
func (l Limits) In(loc string) Limits {
	l.Location = loc
	return l
}

// day is the Card's calendar day at now: the date its room is kept under,
// and the instant it started.
func (l Limits) day(now time.Time) (date, start time.Time) {
	loc := time.UTC
	if l.Location != "" {
		if z, err := time.LoadLocation(l.Location); err == nil {
			loc = z
		}
	}
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// Row is a case version as kept.
type Row struct {
	Case         Case
	Digest       string
	State        string
	Ended        string
	Reserved     int64
	ValidUntil   time.Time
	ApprovedOnce bool
	Authorized   int64
	LeaseHolder  string
	Outcome      string
	IssuedCard   string
	// AsksAgain says it waits because its taf bought the same in this run already.
	AsksAgain bool
	// Refused is the code the connection server refused its pay for before anything left (PayRefused), or "".
	Refused string
	roomDay time.Time
}

// Open records a case's version as held, waiting for its decision. A
// version after the first supersedes the earlier ones and releases any
// room they reserved, in the same transaction.
func (s *Store) Open(ctx context.Context, c Case) (string, error) {
	if err := c.Check(); err != nil {
		return "", err
	}
	digest, err := c.Digest()
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(c)
	now := s.now()
	return digest, pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT version, reserved, room_day, state FROM purchase.cases
			WHERE tenant_id = $1 AND case_id = $2 AND version < $3 AND state IN ('held', 'approved') FOR UPDATE`, c.Tenant, c.CaseID, c.Version)
		if err != nil {
			return err
		}
		type old struct {
			version  int
			reserved int64
			day      *time.Time
			state    string
		}
		var olds []old
		for rows.Next() {
			var o old
			if err := rows.Scan(&o.version, &o.reserved, &o.day, &o.state); err != nil {
				rows.Close()
				return err
			}
			olds = append(olds, o)
		}
		rows.Close()
		for _, o := range olds {
			if err := release(ctx, tx, c.Tenant, c.Card.ID, c.Currency, o.day, o.reserved); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE purchase.cases SET state = 'superseded', reserved = 0, updated_at = $4
				WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, c.Tenant, c.CaseID, o.version, now); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO purchase.cases (tenant_id, case_id, version, digest, body, state, card_id, currency, max_amount, created_at, updated_at, livemode)
			VALUES ($1, $2, $3, $4, $5, 'held', $6, $7, $8, $9, $9, $10)`,
			c.Tenant, c.CaseID, c.Version, digest, body, c.Card.ID, c.Currency, c.Price.Max, now, s.Live)
		return err
	})
}

// Decide decides the case's version: the answer must name its current
// version and digest (else ErrStale). The Card is the ceiling for every
// decision, the owner's included (underCard: ErrOverCard, nothing is
// approved): a fingerprint is a check under the Card's limits, never a way
// past them, and d.Limits are the Card's own. Within limits, KIFF also
// holds for the owner a paused Card's purchase or one in a category the Card
// doesn't open (ErrOutsideLimits). Its room is reserved in the same
// transaction, by a conditional update that fails if another purchase took
// the room first (ErrRoomTaken; the case stays held). Approved, it holds for
// 15 minutes.
func (s *Store) Decide(ctx context.Context, tenant, caseID string, version int, digest string, d Decision) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		return s.DecideTx(ctx, tx, tenant, caseID, version, digest, d)
	})
}

// DecideTx is Decide in tx, a transaction the caller commits: the Card's
// own, so a purchase decided within its limits is approved in the same
// commit as the Card's draw for it (mandate.Request.Along), or not at all.
func (s *Store) DecideTx(ctx context.Context, tx pgx.Tx, tenant, caseID string, version int, digest string, d Decision) error {
	if d.By != ByOwner && d.By != ByCardLimits {
		return fmt.Errorf("purchase: decided by %q", d.By)
	}
	now := s.now()
	r, err := lockLatest(ctx, tx, tenant, caseID)
	if err != nil {
		return err
	}
	if r.Case.Version != version || r.Digest != digest {
		return ErrStale
	}
	if r.State != StateHeld {
		return ErrNotHeld
	}
	c := r.Case
	// The Card is locked before anything is counted, so two decisions on
	// one Card serialize here and the second counts the first. The lock is
	// the whole Card's, not its room row's: the counts span the Card, while
	// a room row is one day in one currency, so two decisions in different
	// currencies, or on either side of midnight, would each take their own
	// row and count without the other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('kiff.purchase.card/' || $1 || '/' || $2, 0))`,
		tenant, c.Card.ID); err != nil {
		return err
	}
	day, _ := d.Limits.day(now)
	if _, err := tx.Exec(ctx, `INSERT INTO purchase.room (tenant_id, card_id, day, currency) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		tenant, c.Card.ID, day, c.Currency); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM purchase.room WHERE tenant_id = $1 AND card_id = $2 AND day = $3 AND currency = $4 FOR UPDATE`,
		tenant, c.Card.ID, day, c.Currency); err != nil {
		return err
	}
	if d.By == ByCardLimits {
		// Every Card's decisions together, so two accounts can't both take the last of the day. After the Card's own lock,
		// always, and nobody who holds this one waits for a Card's.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('kiff.purchase.alone', 0))`); err != nil {
			return err
		}
		if err := s.withinLimits(ctx, tx, c, d.Limits, now); err != nil {
			return err
		}
	}
	if err := underCard(ctx, tx, c, d.Limits, now); err != nil {
		return err
	}
	limit := d.Limits.PerDay
	if d.Limits.AloneUpTo > 0 && d.By == ByOwner {
		limit = 0 // its owner's yes goes past what the Card decides alone, and still counts
	}
	tag, err := tx.Exec(ctx, `UPDATE purchase.room SET used = used + $5
		WHERE tenant_id = $1 AND card_id = $2 AND day = $3 AND currency = $4 AND ($6 = 0 OR used + $5 <= $6)`,
		tenant, c.Card.ID, day, c.Currency, c.Price.Max, limit)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrRoomTaken
	}
	decided, _ := json.Marshal(d)
	_, err = tx.Exec(ctx, `UPDATE purchase.cases SET state = 'approved', decided = $4, reserved = $5, room_day = $6, decided_at = $7, valid_until = $8, updated_at = $7
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version, decided, c.Price.Max, day, now, now.Add(ValidFor*time.Second))
	return err
}

// withinLimits is what KIFF holds for the owner when it decides within
// limits: a paused Card's buying, a category the Card doesn't open, and, on a
// Card that asks above a figure, a purchase over it or past its totals and
// counts. The limits past which nothing buys are underCard's, for every
// decision.
func (s *Store) withinLimits(ctx context.Context, tx Querier, c Case, l Limits, now time.Time) error {
	// A force capture or an over-capture on one of its purchases pauses the
	// Card's buying until the owner resumes it, on the Card its terms go on
	// by too, and a capture on a card no case issued pauses every Card of the
	// account (AllCards). A stop of the owner's own ends as they sign anew.
	var paused bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase.paused WHERE tenant_id = $1 AND (card_id IN ($2, '*') OR card_id = ANY($3) AND reason <> $4))`,
		c.Tenant, c.Card.ID, append([]string{}, l.Before...), StoppedByOwner).Scan(&paused); err != nil {
		return err
	}
	if paused {
		return fmt.Errorf("%w: the Card's buying is paused", ErrOutsideLimits)
	}
	// A case read from a page names no category: the issuer gives it at the
	// authorization, where the single-use card's categories are the Card's
	// and anything else is declined. Only then is the category left to the
	// card; the amounts and counts are checked either way.
	if len(l.Categories) > 0 && c.Merchant.Category != "" && !oneOf(c.Merchant.Category, l.Categories) {
		return fmt.Errorf("%w: a category the Card doesn't open", ErrOutsideLimits)
	}
	if err := atAShopOf(c, l); err != nil {
		return err
	}
	if err := s.boughtInThisRun(ctx, tx, c, now); err != nil {
		return err
	}
	if l.AloneUpTo > 0 {
		if c.Price.Max > l.AloneUpTo {
			return fmt.Errorf("%w: above what the Card buys by itself", ErrOutsideLimits)
		}
		if err := inRoom(ctx, tx, c, l, now, ErrOutsideLimits); err != nil {
			return err
		}
	}
	if err := s.boughtFromBefore(ctx, tx, c); err != nil {
		return err
	}
	if u, err := s.unsettledBefore(ctx, tx, c); err != nil {
		return err
	} else if u != nil {
		return fmt.Errorf("%w: %w", ErrOutsideLimits, ErrUnsettled)
	}
	return s.underCeiling(ctx, tx, c, now)
}

// Querier is what underCard reads with: a transaction, or the pool.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// underCard checks a case against the Card's own limits, for any decision:
// the per-purchase limit, the purchases an hour and a day, counting every
// purchase decided on the Card whoever decided it, and the day's amount. The
// counts are of approvals: an approved purchase that lapsed unused still
// counts in its hour and day (the closed side), and a refused one doesn't. Over
// one is ErrOverCard, naming it. The day's amount is checked again by the
// room's conditional update, which a purchase decided at the same moment can
// still take first (ErrRoomTaken).
func underCard(ctx context.Context, q Querier, c Case, l Limits, now time.Time) error {
	if l.PerPurchase > 0 && c.Price.Max > l.PerPurchase {
		return fmt.Errorf("%w: over the Card's per-purchase limit", ErrOverCard)
	}
	if l.AloneUpTo > 0 {
		return nil // its totals and counts bound what it decides alone (withinLimits)
	}
	return inRoom(ctx, q, c, l, now, ErrOverCard)
}

// inRoom checks a case against the Card's counts and its totals: past one is
// over, naming it. Each total sums the room of its days, with no end to them: a Card's rows are dated where its owner was, so one that ended in
// another place may have bought on a day that's still to come here.
func inRoom(ctx context.Context, q Querier, c Case, l Limits, now time.Time, over error) error {
	count := func(since time.Time) (int, error) {
		var n int
		err := q.QueryRow(ctx, `SELECT count(*) FROM purchase.cases WHERE tenant_id = $1 AND card_id = ANY($2) AND decided_at >= $3
			AND decided IS NOT NULL AND state <> 'superseded' AND case_id <> $4`, c.Tenant, l.counted(c.Card.ID), since, c.CaseID).Scan(&n)
		return n, err
	}
	if l.PerHourCount > 0 {
		n, err := count(now.Add(-time.Hour))
		if err != nil {
			return err
		}
		if n >= l.PerHourCount {
			return fmt.Errorf("%w: over the Card's purchases an hour", over)
		}
	}
	if l.PerDayCount > 0 {
		_, start := l.day(now)
		n, err := count(start)
		if err != nil {
			return err
		}
		if n >= l.PerDayCount {
			return fmt.Errorf("%w: over the Card's purchases a day", over)
		}
	}
	_, today := l.day(now)
	for _, t := range []struct {
		most int64
		days int
		name string
	}{{l.PerDay, 1, "the day"}, {l.PerWeek, 7, "the last 7 days"}, {l.PerMonth, 30, "the last 30 days"}} {
		if t.most == 0 {
			continue
		}
		var used int64
		// By the moment each was decided, and not by the date its room is kept under: that's a day where its own Card is, and
		// one that ended may have been elsewhere.
		err := q.QueryRow(ctx, `SELECT coalesce(sum(reserved), 0)::bigint FROM purchase.cases WHERE tenant_id = $1 AND card_id = ANY($2) AND decided_at >= $3 AND currency = $4`,
			c.Tenant, l.counted(c.Card.ID), today.AddDate(0, 0, 1-t.days), c.Currency).Scan(&used)
		if err != nil {
			return err
		}
		if used+c.Price.Max > t.most {
			return fmt.Errorf("%w: over the Card's limit for %s", over, t.name)
		}
	}
	return nil
}

// Spent is what a Card's totals and counts have had by now, each over its own time.
type Spent struct {
	Day, Week, Month int64
	InHour, InDay    int
}

// SpentBy is what the Cards of ids have bought in currency by now, their days in l's zone, as inRoom counts it. It reserves nothing.
func (s *Store) SpentBy(ctx context.Context, tenant string, ids []string, currency string, l Limits) (b Spent, err error) {
	now := s.now()
	_, start := l.day(now)
	if err = s.Pool.QueryRow(ctx, `SELECT coalesce(sum(reserved) FILTER (WHERE decided_at >= $4), 0)::bigint, coalesce(sum(reserved) FILTER (WHERE decided_at >= $5), 0)::bigint, coalesce(sum(reserved), 0)::bigint
		FROM purchase.cases WHERE tenant_id = $1 AND card_id = ANY($2) AND currency = $3 AND decided_at >= $6`,
		tenant, ids, currency, start, start.AddDate(0, 0, -6), start.AddDate(0, 0, -29)).Scan(&b.Day, &b.Week, &b.Month); err != nil {
		return Spent{}, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE decided_at >= $3), count(*) FILTER (WHERE decided_at >= $4) FROM purchase.cases
		WHERE tenant_id = $1 AND card_id = ANY($2) AND decided_at >= least($3, $4) AND decided IS NOT NULL AND state <> 'superseded'`,
		tenant, ids, now.Add(-time.Hour), start).Scan(&b.InHour, &b.InDay)
	return b, err
}

// OverCard says whether a held case is already over the Card's own limits as
// they stand (underCard), so a pay over them is refused at once rather than
// held for an approval that can't let it through. It reserves nothing: the
// decision checks again in its own transaction.
func (s *Store) OverCard(ctx context.Context, c Case, l Limits) error {
	return underCard(ctx, s.Pool, c, l, s.now())
}

// Alone says whether the Card would decide a held case by itself as its limits
// stand: ErrOutsideLimits is one that waits for its owner. It reserves nothing,
// as OverCard doesn't.
func (s *Store) Alone(ctx context.Context, c Case, l Limits) error {
	return s.withinLimits(ctx, s.Pool, c, l, s.now())
}

// Refuse ends a held case the owner refused. No room was reserved.
func (s *Store) Refuse(ctx context.Context, tenant, caseID string, version int, digest string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		return s.RefuseTx(ctx, tx, tenant, caseID, version, digest)
	})
}

// RefuseTx is Refuse in tx, a transaction the caller commits: the Card's
// own, so a purchase its Card refused is ended in the same commit as that
// decision, and no approval can find it held afterwards.
func (s *Store) RefuseTx(ctx context.Context, tx pgx.Tx, tenant, caseID string, version int, digest string) error {
	r, err := lockLatest(ctx, tx, tenant, caseID)
	if err != nil {
		return err
	}
	if r.Case.Version != version || r.Digest != digest {
		return ErrStale
	}
	if r.State != StateHeld {
		return ErrNotHeld
	}
	_, err = tx.Exec(ctx, `UPDATE purchase.cases SET state = 'refused', updated_at = $4 WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version, s.now())
	return err
}

// Lease takes the case version's one execution: an approved case, within
// its time, whose outcome isn't unknown. A second call gets the case as it
// is, never a second execution: taken reports whether this call took it.
// ErrUnsettled where another pay for the same things at the same shop is
// under way or has no known end, whenever each was approved: leases of one
// shop's purchases are taken one at a time, so of two at once one is.
func (s *Store) Lease(ctx context.Context, tenant, caseID string, version int, holder string) (r Row, taken bool, err error) {
	now := s.now()
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if r, err = lockVersion(ctx, tx, tenant, caseID, version); err != nil {
			return err
		}
		if r.State != StateApproved || !r.ValidUntil.After(now) || r.Outcome == OutcomeUnknown {
			return nil
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('kiff.purchase.shop/' || $1 || '/' || $2, 0))`,
			tenant, strings.ToLower(strings.TrimSpace(r.Case.Merchant.Site))); err != nil {
			return err
		}
		if u, err := s.unsettledBefore(ctx, tx, r.Case); err != nil {
			return err
		} else if u != nil {
			return ErrUnsettled
		}
		if _, err := tx.Exec(ctx, `UPDATE purchase.cases SET state = 'executing', lease_holder = $4, lease_until = valid_until, updated_at = $5
			WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, tenant, caseID, version, holder, now); err != nil {
			return err
		}
		taken = true
		r, err = lockVersion(ctx, tx, tenant, caseID, version)
		return err
	})
	return r, taken && err == nil, err
}

// Finish ends the lease's execution: ordered is done; unknown blocks every
// further execution until reconciled; not ordered, with why, ends it with
// nothing bought and releases its room, unless an authorization stands on
// its card: then it's unknown. Only the lease's holder finishes.
func (s *Store) Finish(ctx context.Context, tenant, caseID string, version int, holder, outcome, ended string) error {
	now := s.now()
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		r, err := lockVersion(ctx, tx, tenant, caseID, version)
		if err != nil {
			return err
		}
		if r.State != StateExecuting || r.LeaseHolder != holder {
			return fmt.Errorf("purchase: %s doesn't hold this case's lease", holder)
		}
		switch outcome {
		case OutcomeOrdered:
			return setState(ctx, tx, r, StateDone, OutcomeOrdered, "", now)
		case OutcomeUnknown:
			return setState(ctx, tx, r, StateUnknown, OutcomeUnknown, "", now)
		case OutcomeNotOrdered:
			// Money authorized on the card isn't "not ordered" for sure:
			// it's unknown until reconciled, and its room stays reserved.
			if r.Authorized > 0 {
				return setState(ctx, tx, r, StateUnknown, OutcomeUnknown, "", now)
			}
			if err := release(ctx, tx, tenant, r.Case.Card.ID, r.Case.Currency, dayOf(r), r.Reserved); err != nil {
				return err
			}
			return setState(ctx, tx, r, StateNotBought, OutcomeNotOrdered, ended, now)
		}
		return fmt.Errorf("purchase: outcome %q", outcome)
	})
}

// Reconcile settles an unknown outcome: an order exists (done), or none does,
// and the case ends for good, its room released. It never runs again, however
// much of its time is left: what's bought next is a purchase of its own, so
// two never stand for one yes. Nothing else moves an unknown case.
func (s *Store) Reconcile(ctx context.Context, tenant, caseID string, version int, ordered bool) error {
	now := s.now()
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		r, err := lockVersion(ctx, tx, tenant, caseID, version)
		if err != nil {
			return err
		}
		if r.State != StateUnknown {
			return ErrNotUnknown
		}
		if ordered {
			return setState(ctx, tx, r, StateDone, OutcomeOrdered, "", now)
		}
		if err := release(ctx, tx, tenant, r.Case.Card.ID, r.Case.Currency, dayOf(r), r.Reserved); err != nil {
			return err
		}
		ended := ""
		if r.Authorized > 0 {
			ended = EndedDeclinedAtAuth
		}
		return setState(ctx, tx, r, StateNotBought, OutcomeNotOrdered, ended, now)
	})
}

// Expire ends approved cases past their time with no execution, releasing
// their room. It answers how many ended.
func (s *Store) Expire(ctx context.Context) (int, error) {
	now := s.now()
	n := 0
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		if n, err = endAll(ctx, tx, StateExpired, now, `SELECT c.tenant_id, c.case_id, c.version FROM purchase.cases c
			WHERE c.state = 'approved' AND c.valid_until <= $1 FOR UPDATE SKIP LOCKED`, now, ""); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM purchase.checkout_nonces WHERE at < $1`, now.Add(-nonceKept))
		return err
	})
	return n, err
}

// payPermit is that the pay's permit was minted for the case c: the
// connection server takes no pay of a case without it.
const payPermit = `EXISTS (SELECT 1 FROM cloud_meta.permit_bindings b WHERE b.tenant_id = c.tenant_id AND b.op = c.lease_holder || ':pay' AND b.minted_at IS NOT NULL)`

// mayHaveBeenPaid is that money may have moved on the case c: anything of the bank's stands on it, or its pay had its permit
// and the connection server hasn't said that it refused it with nothing sent (PayRefused).
const mayHaveBeenPaid = `(c.authorized > 0
	OR EXISTS (SELECT 1 FROM purchase.authorizations a WHERE a.tenant_id = c.tenant_id AND a.case_id = c.case_id AND a.version = c.version)
	OR EXISTS (SELECT 1 FROM purchase.card_events e WHERE e.tenant_id = c.tenant_id AND e.case_id = c.case_id AND e.version = c.version)
	OR (c.pay_refused = '' AND ` + payPermit + `))`

// unsentAfter is how long past its lease a case whose pay's permit was never
// minted is ended: a request that found the case in time has minted by then.
const unsentAfter = 2 * time.Minute

// EndUnsent ends, as not bought, each execution past its lease that can't
// have been paid (mayHaveBeenPaid): one whose pay's permit KIFF never minted,
// since it stopped before (no card, no record of it, a halt), and one whose
// pay the connection server refused with nothing sent (PayRefused), where
// KIFF's own record has nothing of the bank's. Its room is given back, its owner isn't asked whether it happened,
// and the same things can be bought. It answers how many it ended.
//
// It never ends one whose pay leaves meanwhile, whatever the timing: each case
// is locked and its permit read again, and a pay's permit is given out only
// once StillExecuting has read the case after the permit was marked.
func (s *Store) EndUnsent(ctx context.Context) (int, error) {
	now := s.now()
	n := 0
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		n, err = endAll(ctx, tx, StateNotBought, now, `SELECT c.tenant_id, c.case_id, c.version FROM purchase.cases c
			WHERE c.state = 'executing' AND c.lease_until <= $1 AND c.pay_assignment = '' AND NOT `+mayHaveBeenPaid+` FOR UPDATE OF c SKIP LOCKED`, now.Add(-unsentAfter), "(c.pay_assignment <> '' OR "+mayHaveBeenPaid+")")
		return err
	})
	return n, err
}

// StillExecuting is whether a case version is executing under holder, read
// after whatever is ending it has ended it. A pay's permit is marked first and
// given out only if this says yes.
func (s *Store) StillExecuting(ctx context.Context, tenant, caseID string, version int, holder string) (bool, error) {
	var state, held string
	if err := s.Pool.QueryRow(ctx, `SELECT state, lease_holder FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3 FOR SHARE`,
		tenant, caseID, version).Scan(&state, &held); err != nil {
		return false, err
	}
	return state == StateExecuting && held == holder, nil
}

// endAll ends each case that query (at one time) finds, as not used in its
// time, with its room given back; but one of which unless is true once it's
// locked ("" for none).
func endAll(ctx context.Context, tx pgx.Tx, state string, now time.Time, query string, at time.Time, unless string) (int, error) {
	n := 0
	err := func() error {
		rows, err := tx.Query(ctx, query, at)
		if err != nil {
			return err
		}
		type key struct {
			tenant, id string
			version    int
		}
		var keys []key
		for rows.Next() {
			var k key
			if err := rows.Scan(&k.tenant, &k.id, &k.version); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, k)
		}
		rows.Close()
		for _, k := range keys {
			r, err := lockVersion(ctx, tx, k.tenant, k.id, k.version)
			if err != nil {
				return err
			}
			if unless != "" {
				var is bool
				if err := tx.QueryRow(ctx, `SELECT `+unless+` FROM purchase.cases c WHERE c.tenant_id = $1 AND c.case_id = $2 AND c.version = $3`, k.tenant, k.id, k.version).Scan(&is); err != nil {
					return err
				} else if is {
					continue
				}
			}
			if err := release(ctx, tx, k.tenant, r.Case.Card.ID, r.Case.Currency, dayOf(r), r.Reserved); err != nil {
				return err
			}
			ended, outcome := EndedNotUsedInTime, r.Outcome
			if r.Refused != "" && state == StateNotBought {
				outcome = OutcomeNotOrdered
				ended, _ = contract.PayRefused{V: contract.PayRefusedLabel, Code: r.Refused}.NothingLeft()
			}
			if err := setState(ctx, tx, r, state, outcome, ended, now); err != nil {
				return err
			}
			n++
		}
		return nil
	}()
	return n, err
}

// SweepLeases moves an execution whose holder never finished, past its
// lease, to unknown: nothing executes it again until reconciliation says
// whether an order exists. A pay already submitted isn't its holder's to
// finish but the reconciler's, which settles it on a pull or, past its
// wait, asks the owner (restarts included: KIFF's own pass needs no pull),
// so the sweep leaves it executing past its lease. One that can't have been
// paid (mayHaveBeenPaid) is EndUnsent's. It answers how many it moved.
func (s *Store) SweepLeases(ctx context.Context) (int, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.cases c SET state = 'unknown', outcome = 'unknown', updated_at = $1
		WHERE c.state = 'executing' AND c.lease_until <= $1 AND c.pay_assignment = '' AND `+mayHaveBeenPaid, s.now())
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// PayRefused keeps, with the case it's of, the code of the connection server's signed word that it refused the case's pay with
// nothing sent. Nothing ends by it yet: from now on no charge on its card is approved (Check), and at its lease's end the case
// is over with nothing bought, unless the bank says otherwise (EndUnsent). ErrNotExecuting for one that isn't this holder's
// execution, or whose pay was handed over.
func (s *Store) PayRefused(ctx context.Context, tenant, caseID string, version int, holder, digest, code string) error {
	if holder == "" || digest == "" || code == "" {
		return ErrNotExecuting
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET pay_refused = $6, updated_at = $7
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND state = 'executing' AND lease_holder = $4 AND digest = $5 AND pay_assignment = '' AND pay_refused IN ('', $6)`,
		tenant, caseID, version, holder, digest, code, s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotExecuting
	}
	return nil
}

// AttachCard records the single-use card issued for an approved case: the
// one card the live authorization finds it by.
func (s *Store) AttachCard(ctx context.Context, tenant, caseID string, version int, card string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET issued_card = $4, updated_at = $5
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND state IN ('approved', 'executing') AND issued_card = ''`,
		tenant, caseID, version, card, s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("purchase: the case can't take a card now")
	}
	return nil
}

// Hold records the hold KIFF opened for a held case version, which the
// owner answers: once, and only while the case is held. The same hold said
// again is no error. again says why it waits (Row.AsksAgain).
func (s *Store) Hold(ctx context.Context, tenant, caseID string, version int, exceptionID string, again bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET exception_id = $4, updated_at = $5, asks_again = $6
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND state = 'held' AND exception_id IN ('', $4)`, tenant, caseID, version, exceptionID, s.now(), again)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotHeld
	}
	return nil
}

// ByException reads the case version a hold was opened for.
func (s *Store) ByException(ctx context.Context, tenant, exceptionID string) (Row, error) {
	if exceptionID == "" {
		return Row{}, ErrNoCase
	}
	return scanRow(s.Pool.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE tenant_id = $1 AND exception_id = $2`, tenant, exceptionID))
}

// Latest reads a case's newest version.
func (s *Store) Latest(ctx context.Context, tenant, caseID string) (Row, error) {
	return scanRow(s.Pool.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 ORDER BY version DESC LIMIT 1`, tenant, caseID))
}

// Get reads a case version.
func (s *Store) Get(ctx context.Context, tenant, caseID string, version int) (Row, error) {
	return scanRow(s.Pool.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, tenant, caseID, version))
}

const rowCols = `body, digest, state, ended, reserved, valid_until, approved_once, authorized, lease_holder, outcome, issued_card, room_day, asks_again, pay_refused`

func scanRow(row pgx.Row) (Row, error) {
	var r Row
	var body []byte
	var until, day *time.Time
	err := row.Scan(&body, &r.Digest, &r.State, &r.Ended, &r.Reserved, &until, &r.ApprovedOnce, &r.Authorized, &r.LeaseHolder, &r.Outcome, &r.IssuedCard, &day, &r.AsksAgain, &r.Refused)
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, ErrNoCase
	}
	if err != nil {
		return Row{}, err
	}
	if until != nil {
		r.ValidUntil = *until
	}
	if day != nil {
		r.roomDay = *day
	}
	return r, json.Unmarshal(body, &r.Case)
}

func lockLatest(ctx context.Context, tx pgx.Tx, tenant, caseID string) (Row, error) {
	return scanRow(tx.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 ORDER BY version DESC LIMIT 1 FOR UPDATE`, tenant, caseID))
}

func lockVersion(ctx context.Context, tx pgx.Tx, tenant, caseID string, version int) (Row, error) {
	return scanRow(tx.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3 FOR UPDATE`, tenant, caseID, version))
}

func setState(ctx context.Context, tx pgx.Tx, r Row, state, outcome, ended string, now time.Time) error {
	if !CanMove(r.State, state) {
		return fmt.Errorf("purchase: a %s case can't become %s", r.State, state)
	}
	reserved := r.Reserved
	if state == StateNotBought || state == StateExpired {
		reserved = 0
	}
	_, err := tx.Exec(ctx, `UPDATE purchase.cases SET state = $4, outcome = $5, ended = $6, reserved = $7, updated_at = $8
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, r.Case.Tenant, r.Case.CaseID, r.Case.Version, state, outcome, ended, reserved, now)
	return err
}

func release(ctx context.Context, tx pgx.Tx, tenant, card, currency string, day *time.Time, amount int64) error {
	if day == nil || amount == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE purchase.room SET used = GREATEST(used - $5, 0) WHERE tenant_id = $1 AND card_id = $2 AND day = $3 AND currency = $4`,
		tenant, card, *day, currency, amount)
	return err
}

func dayOf(r Row) *time.Time {
	if r.roomDay.IsZero() {
		return nil
	}
	d := r.roomDay
	return &d
}
