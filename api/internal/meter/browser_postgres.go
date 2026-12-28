package meter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kiff/cloud/api/internal/onetx"
)

// A browser hold's key: what planque proves the session's settle with. It's
// answered once, when the hold is made; only its hash is kept.
const browserKeyPrefix = "kbh_"

// The refusals of a browser hold's routes.
var (
	// ErrBrowserHoldNotFound: no hold has this id and this key.
	ErrBrowserHoldNotFound = errors.New("meter: no such browser hold")
	// ErrBrowserHoldTaken: the account has a hold for this session already.
	ErrBrowserHoldTaken = errors.New("meter: the browser session has a hold")
)

// NewBrowserKey makes a hold's key and its hash.
func NewBrowserKey() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("meter: browser key: %w", err)
	}
	key := browserKeyPrefix + base64.RawURLEncoding.EncodeToString(b)
	return key, BrowserKeyHash(key), nil
}

// BrowserKeyHash is a key's hash as kept, nil for anything that isn't a
// browser hold's key.
func BrowserKeyHash(key string) []byte {
	raw, ok := strings.CutPrefix(key, browserKeyPrefix)
	if !ok {
		return nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 {
		return nil
	}
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// InsertBrowserHold keeps h, with its key's hash, in tx. The caller holds
// the account's credit lock (LockVoice, which voice's holds take too, so
// the two never hold the same credits) and worked out h's cap under it.
func (p *Postgres) InsertBrowserHold(ctx context.Context, tx pgx.Tx, h BrowserHold, keyHash []byte) error {
	if len(keyHash) != sha256.Size {
		return errors.New("meter: a browser hold needs its key's hash")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.browser_holds (id, tenant_id, session_id, key_hash, period_start, period_end, made_at,
		       bound_seconds, held_credits, run_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		h.ID, h.Tenant, h.Session, keyHash, h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC(), h.Seconds, h.HeldCredits, h.Run)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "browser_holds_tenant_id_session_id_key" {
		return ErrBrowserHoldTaken
	}
	if err != nil {
		return fmt.Errorf("meter: keep browser hold: %w", err)
	}
	return nil
}

const browserHoldColumns = `id, tenant_id, session_id, period_start, period_end, made_at, bound_seconds, held_credits,
	settled_at, seconds, credits, run_id`

func scanBrowserHold(row pgx.Row) (BrowserHold, error) {
	var h BrowserHold
	if err := row.Scan(&h.ID, &h.Tenant, &h.Session, &h.PeriodStart, &h.PeriodEnd, &h.Made, &h.Seconds, &h.HeldCredits,
		&h.Settled, &h.Used, &h.Credits, &h.Run); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BrowserHold{}, ErrBrowserHoldNotFound
		}
		return BrowserHold{}, err
	}
	h.PeriodStart, h.PeriodEnd, h.Made = h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC()
	if h.Settled != nil {
		t := h.Settled.UTC()
		h.Settled = &t
	}
	return h, nil
}

// SettleBrowserHold settles the hold id, whose key hashes to keyHash, at the
// seconds its close reports, held to its bound and the clock (Counted). It
// settles once: a hold already settled, by an earlier close or the sweep, is
// answered as it stands, unchanged.
func (p *Postgres) SettleBrowserHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (BrowserHold, error) {
	if id == "" || len(keyHash) != sha256.Size {
		return BrowserHold{}, ErrBrowserHoldNotFound
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return BrowserHold{}, fmt.Errorf("meter: browser hold: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h, err := scanBrowserHold(tx.QueryRow(ctx, `SELECT `+browserHoldColumns+` FROM cloud_meta.browser_holds
		 WHERE id = $1 AND key_hash = $2 FOR UPDATE`, id, keyHash))
	if err != nil {
		return BrowserHold{}, err
	}
	if h.Settled != nil {
		return h, nil
	}
	if err := settleBrowser(ctx, tx, &h, h.Counted(seconds, now), now); err != nil {
		return BrowserHold{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return BrowserHold{}, fmt.Errorf("meter: browser hold: %w", err)
	}
	return h, nil
}

// settleBrowser settles h, locked in tx, at seconds (already counted). A
// session in no run: what it used becomes a counted run, browser:<id>,
// ending in the period it was made in. A run's session: its seconds join
// the run's (run_browser), charged with the run's AI credits, rounded once
// (chargeRunBrowser); the hold itself charges nothing. Each commits with
// the settle or not at all.
func settleBrowser(ctx context.Context, tx pgx.Tx, h *BrowserHold, seconds int64, now time.Time) error {
	u := h.UseOf(seconds)
	at := now.UTC()
	if h.Run != "" {
		u.Credits = 0
	}
	tag, err := tx.Exec(ctx, `UPDATE cloud_meta.browser_holds SET settled_at = $2, seconds = $3, credits = $4
		 WHERE id = $1 AND settled_at IS NULL`, h.ID, at, u.Seconds, u.Credits)
	if err != nil {
		return fmt.Errorf("meter: settle browser hold: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("meter: settle browser hold %s: settled already", h.ID)
	}
	if h.Run != "" {
		if err := addRunBrowser(ctx, tx, *h, u.Seconds, at); err != nil {
			return err
		}
	} else if u.Credits > 0 {
		last := h.PeriodEnd.Add(-time.Millisecond)
		started := minTime(h.Made, last)
		ended := minTime(started.Add(time.Duration(u.Seconds)*time.Second), last)
		if _, err := tx.Exec(ctx, `
			INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, trigger, source, started_at, ended_at,
			       cost_micro_usd, counted, credits)
			VALUES ($1, $2, '', 'browser', 'session', $3, $4, 0, TRUE, $5)`,
			h.Tenant, BrowserRunID(h.ID), started, ended, u.Credits); err != nil {
			return fmt.Errorf("meter: keep browser run: %w", err)
		}
	}
	h.Settled, h.Used, h.Credits = &at, u.Seconds, u.Credits
	return nil
}

// BrowserRunID is the run a settled hold's credits are kept as.
func BrowserRunID(holdID string) string { return "browser:" + holdID }

// SweepBrowserHolds settles each hold whose lease ended more than
// BrowserSweepGrace before now with no close, at its whole bound: a session
// whose planque stopped mid-way is never charged nothing, and no hold stays
// open past its bound. It returns how many it settled. A hold it can't
// settle doesn't stop the others: its error is returned with theirs.
func (p *Postgres) SweepBrowserHolds(ctx context.Context, now time.Time) (int, error) {
	rows, err := p.pool.Query(ctx, `SELECT id FROM cloud_meta.browser_holds
		 WHERE settled_at IS NULL AND made_at + make_interval(secs => bound_seconds) < $1
		 ORDER BY made_at LIMIT 500`, now.Add(-BrowserSweepGrace).UTC())
	if err != nil {
		return 0, fmt.Errorf("meter: ended browser holds: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, fmt.Errorf("meter: ended browser holds: %w", err)
	}
	n := 0
	var errs []error
	for _, id := range ids {
		settled, err := p.sweepBrowserOne(ctx, id, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if settled {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (p *Postgres) sweepBrowserOne(ctx context.Context, id string, now time.Time) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("meter: sweep browser hold: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h, err := scanBrowserHold(tx.QueryRow(ctx, `SELECT `+browserHoldColumns+` FROM cloud_meta.browser_holds
		 WHERE id = $1 AND settled_at IS NULL FOR UPDATE SKIP LOCKED`, id))
	if errors.Is(err, ErrBrowserHoldNotFound) {
		return false, nil // settled meanwhile, or being settled
	}
	if err != nil {
		return false, fmt.Errorf("meter: sweep browser hold: %w", err)
	}
	if !h.Abandoned(now) {
		return false, nil
	}
	if err := settleBrowser(ctx, tx, &h, h.Seconds, now); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// PruneBrowser deletes the holds settled more than BrowserHoldKept before
// now, and the runs' browser seconds whose period ended that long ago: by
// then each was charged, with its report or alone.
func (p *Postgres) PruneBrowser(ctx context.Context, now time.Time) error {
	if _, err := p.pool.Exec(ctx, `DELETE FROM cloud_meta.browser_holds WHERE settled_at < $1`, now.Add(-BrowserHoldKept).UTC()); err != nil {
		return fmt.Errorf("meter: prune browser holds: %w", err)
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM cloud_meta.run_browser WHERE period_end < $1`, now.Add(-BrowserHoldKept).UTC()); err != nil {
		return fmt.Errorf("meter: prune runs' browser seconds: %w", err)
	}
	return nil
}

// creditGates let one request per account (by stripe) of this server wait
// on the account's credit lock. A waiter holds a pool connection, so without
// the gate enough holds of one account asked at once would take every one of
// them, and other accounts' calls would wait for their turn. Each
// meter has its own, as each server does: across servers, the lock alone
// keeps the holds apart.
type creditGates [64]chan struct{}

func newCreditGates() *creditGates {
	var g creditGates
	for i := range g {
		g[i] = make(chan struct{}, 1)
	}
	return &g
}

// creditLockWait is the longest a hold waits on another process's hold of
// the same account before it fails closed.
const creditLockWait = "5s"

// WithCreditLock runs fn in one transaction that holds tenantID's credit lock, which fn's context carries (onetx)
// (LockVoice, the lock voice's holds take), and commits only when fn
// returns nil: a browser hold is worked out and kept under it, so no two
// holds of the account hold the same credits.
func (p *Postgres) WithCreditLock(ctx context.Context, tenantID string, fn func(context.Context, pgx.Tx) error) error {
	h := fnv.New32a()
	_, _ = h.Write([]byte(tenantID))
	gate := p.gates[h.Sum32()%uint32(len(p.gates))]
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return fmt.Errorf("meter: credit lock: %w", ctx.Err())
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("meter: credit lock: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+creditLockWait+`'`); err != nil {
		return fmt.Errorf("meter: credit lock: %w", err)
	}
	if err := p.LockVoice(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := fn(onetx.With(ctx, p.pool, tx), tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
