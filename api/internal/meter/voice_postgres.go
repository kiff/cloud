package meter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/api/internal/onetx"
)

// A hold's key: what tafs cloud proves a call's check and settle with. It's
// answered once, when the hold is made; only its hash is kept.
const voiceKeyPrefix = "kvh_"

// The refusals of a hold's routes.
var (
	// ErrVoiceHoldNotFound: no hold has this id and this key.
	ErrVoiceHoldNotFound = errors.New("meter: no such voice hold")
	// ErrVoiceHoldNotOpened: its call was never opened, so it has no count.
	ErrVoiceHoldNotOpened = errors.New("meter: the voice hold's call isn't open")
	// ErrVoiceHoldSettled: it was settled already.
	ErrVoiceHoldSettled = errors.New("meter: the voice hold is settled")
	// ErrVoiceExtendKey: an extend with no idempotency key, or one too long.
	ErrVoiceExtendKey = errors.New("meter: a voice extend needs its key")
	// ErrVoiceExtendEarly: the hold still covers more than VoiceExtendMargin
	// of its call.
	ErrVoiceExtendEarly = errors.New("meter: the voice hold still covers its call")
)

// NewVoiceKey makes a hold's key and its hash.
func NewVoiceKey() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("meter: voice key: %w", err)
	}
	key := voiceKeyPrefix + base64.RawURLEncoding.EncodeToString(b)
	return key, VoiceKeyHash(key), nil
}

// VoiceKeyHash is a key's hash as kept, nil for anything that isn't a
// hold's key.
func VoiceKeyHash(key string) []byte {
	raw, ok := strings.CutPrefix(key, voiceKeyPrefix)
	if !ok {
		return nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 {
		return nil
	}
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// LockVoice takes tenantID's voice lock until tx ends: holds are made one
// at a time per account, so each reads the others' credits and seconds.
func (p *Postgres) LockVoice(ctx context.Context, tx pgx.Tx, tenantID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('voice_holds:' || $1))`, tenantID); err != nil {
		return fmt.Errorf("meter: voice lock: %w", err)
	}
	return nil
}

// VoiceIncludedUsed are tenantID's included seconds used or held in the
// period that starts at periodStart.
func (p *Postgres) VoiceIncludedUsed(ctx context.Context, tenantID string, periodStart time.Time) (int64, error) {
	var used int64
	err := onetx.Of(ctx, p.pool).QueryRow(ctx, `SELECT used_seconds FROM cloud_meta.voice_included WHERE tenant_id = $1 AND period_start = $2`,
		tenantID, periodStart.UTC()).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("meter: voice included: %w", err)
	}
	return used, nil
}

// InsertVoiceHold keeps h, with its key's hash, in tx, and holds its
// included seconds on its period's count. The caller holds the voice lock
// and worked out h's cap under it.
func (p *Postgres) InsertVoiceHold(ctx context.Context, tx pgx.Tx, h VoiceHold, keyHash []byte) error {
	if len(keyHash) != sha256.Size {
		return errors.New("meter: a voice hold needs its key's hash")
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO cloud_meta.voice_holds (id, tenant_id, taf, agent_id, subject, session_id, key_hash, period_start,
		       period_end, made_at, max_seconds, included_seconds, held_credits)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		h.ID, h.Tenant, h.Taf, h.Agent, h.Subject, h.Session, keyHash, h.PeriodStart.UTC(), h.PeriodEnd.UTC(),
		h.Made.UTC(), h.MaxSeconds, h.IncludedSeconds, h.HeldCredits); err != nil {
		return fmt.Errorf("meter: keep voice hold: %w", err)
	}
	if h.IncludedSeconds > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO cloud_meta.voice_included (tenant_id, period_start, used_seconds) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, period_start) DO UPDATE SET used_seconds = voice_included.used_seconds + EXCLUDED.used_seconds`,
			h.Tenant, h.PeriodStart.UTC(), h.IncludedSeconds); err != nil {
			return fmt.Errorf("meter: hold included voice: %w", err)
		}
	}
	return nil
}

const voiceHoldColumns = `id, tenant_id, taf, agent_id, subject, session_id, period_start, period_end, made_at, opened_at,
	max_seconds, included_seconds, held_credits, last_seconds, last_check_at, settled_at, seconds, credits`

func scanVoiceHold(row pgx.Row) (VoiceHold, error) {
	var h VoiceHold
	if err := row.Scan(&h.ID, &h.Tenant, &h.Taf, &h.Agent, &h.Subject, &h.Session, &h.PeriodStart, &h.PeriodEnd, &h.Made,
		&h.Opened, &h.MaxSeconds, &h.IncludedSeconds, &h.HeldCredits, &h.LastSeconds, &h.LastCheck, &h.Settled,
		&h.Seconds, &h.Credits); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VoiceHold{}, ErrVoiceHoldNotFound
		}
		return VoiceHold{}, err
	}
	h.PeriodStart, h.PeriodEnd, h.Made = h.PeriodStart.UTC(), h.PeriodEnd.UTC(), h.Made.UTC()
	for _, t := range []*time.Time{h.Opened, h.LastCheck, h.Settled} {
		if t != nil {
			*t = t.UTC()
		}
	}
	return h, nil
}

// lockedHold reads the hold whose id is id and whose key hashes to keyHash,
// locked until tx ends. Both must match.
func lockedHold(ctx context.Context, tx pgx.Tx, id string, keyHash []byte) (VoiceHold, error) {
	if id == "" || len(keyHash) != sha256.Size {
		return VoiceHold{}, ErrVoiceHoldNotFound
	}
	return scanVoiceHold(tx.QueryRow(ctx, `SELECT `+voiceHoldColumns+` FROM cloud_meta.voice_holds
		 WHERE id = $1 AND key_hash = $2 FOR UPDATE`, id, keyHash))
}

// withHold runs fn on the hold id with keyHash, locked, in one transaction.
func (p *Postgres) withHold(ctx context.Context, id string, keyHash []byte, fn func(pgx.Tx, *VoiceHold) error) (VoiceHold, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return VoiceHold{}, fmt.Errorf("meter: voice hold: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h, err := lockedHold(ctx, tx, id, keyHash)
	if err != nil {
		return VoiceHold{}, err
	}
	if err := fn(tx, &h); err != nil {
		return h, err
	}
	if err := tx.Commit(ctx); err != nil {
		return VoiceHold{}, fmt.Errorf("meter: voice hold: %w", err)
	}
	return h, nil
}

// OpenVoiceHold marks the hold's call as open, at now: tafs cloud redeemed
// its ticket. Its wall clock starts here. Opening again changes nothing.
func (p *Postgres) OpenVoiceHold(ctx context.Context, id string, keyHash []byte, now time.Time) (VoiceHold, error) {
	return p.withHold(ctx, id, keyHash, func(tx pgx.Tx, h *VoiceHold) error {
		if h.Settled != nil {
			return ErrVoiceHoldSettled
		}
		if h.Opened != nil {
			return nil
		}
		at := now.UTC()
		h.Opened = &at
		_, err := tx.Exec(ctx, `UPDATE cloud_meta.voice_holds SET opened_at = $2 WHERE id = $1`, h.ID, at)
		return err
	})
}

// CheckVoiceHold keeps the relay's count, seconds, as the call's last at
// now: within its cap and the wall clock since it opened, never lower than
// before.
func (p *Postgres) CheckVoiceHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (VoiceHold, error) {
	return p.withHold(ctx, id, keyHash, func(tx pgx.Tx, h *VoiceHold) error {
		if h.Settled != nil {
			return ErrVoiceHoldSettled
		}
		if h.Opened == nil {
			return ErrVoiceHoldNotOpened
		}
		at := now.UTC()
		h.LastSeconds, h.LastCheck = max(h.LastSeconds, h.Counted(seconds, now)), &at
		_, err := tx.Exec(ctx, `UPDATE cloud_meta.voice_holds SET last_seconds = $2, last_check_at = $3 WHERE id = $1`,
			h.ID, h.LastSeconds, at)
		return err
	})
}

// ExtendVoiceHold adds to the open hold id, with keyHash, what more answers
// for it under the account's voice lock: more seconds, of them included
// ones, and the credits held for the rest, as a hold's first take is worked
// out. op is the extend's idempotency key: an extend already taken under it
// answers the hold as it is, so a retry takes once. A hold that's settled,
// or never opened, isn't extended; nor is one that still covers more than
// VoiceExtendMargin past the call's last count (ErrVoiceExtendEarly), nor
// one more refuses, whose error is returned as it is.
func (p *Postgres) ExtendVoiceHold(ctx context.Context, id string, keyHash []byte, op string, now time.Time,
	more func(ctx context.Context, h VoiceHold) (VoiceCap, error)) (VoiceHold, error) {
	if op == "" || len(op) > 128 {
		return VoiceHold{}, ErrVoiceExtendKey
	}
	return p.withHold(ctx, id, keyHash, func(tx pgx.Tx, h *VoiceHold) error {
		if h.Settled != nil {
			return ErrVoiceHoldSettled
		}
		if h.Opened == nil {
			return ErrVoiceHoldNotOpened
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.voice_hold_extends WHERE hold_id = $1 AND op = $2)`,
			h.ID, op).Scan(&taken); err != nil {
			return fmt.Errorf("meter: voice extend: %w", err)
		}
		if taken {
			return nil
		}
		if h.MaxSeconds-h.Counted(h.LastSeconds, now) > VoiceExtendMargin {
			return ErrVoiceExtendEarly
		}
		if err := p.LockVoice(ctx, tx, h.Tenant); err != nil {
			return err
		}
		c, err := more(onetx.With(ctx, p.pool, tx), *h)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE cloud_meta.voice_holds SET max_seconds = max_seconds + $2,
			 included_seconds = included_seconds + $3, held_credits = held_credits + $4 WHERE id = $1`,
			h.ID, c.MaxSeconds, c.IncludedSeconds, c.HeldCredits); err != nil {
			return fmt.Errorf("meter: extend voice hold: %w", err)
		}
		if c.IncludedSeconds > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO cloud_meta.voice_included (tenant_id, period_start, used_seconds) VALUES ($1, $2, $3)
				ON CONFLICT (tenant_id, period_start) DO UPDATE SET used_seconds = voice_included.used_seconds + EXCLUDED.used_seconds`,
				h.Tenant, h.PeriodStart.UTC(), c.IncludedSeconds); err != nil {
				return fmt.Errorf("meter: hold included voice: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cloud_meta.voice_hold_extends (hold_id, op, added_seconds, added_included, added_credits, made_at)
			 VALUES ($1, $2, $3, $4, $5, $6)`, h.ID, op, c.MaxSeconds, c.IncludedSeconds, c.HeldCredits, now.UTC()); err != nil {
			return fmt.Errorf("meter: keep voice extend: %w", err)
		}
		h.MaxSeconds += c.MaxSeconds
		h.IncludedSeconds += c.IncludedSeconds
		h.HeldCredits += c.HeldCredits
		return nil
	})
}

// SettleVoiceHold settles the hold at the relay's last count, seconds, at
// now: once, and never below a count a check already took, as a check never
// lowers it. A hold settled already is returned as it was.
func (p *Postgres) SettleVoiceHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (VoiceHold, error) {
	return p.withHold(ctx, id, keyHash, func(tx pgx.Tx, h *VoiceHold) error {
		if h.Settled != nil {
			return nil
		}
		return settleVoice(ctx, tx, h, max(h.LastSeconds, h.Counted(seconds, now)), now)
	})
}

// settleVoice settles h, locked in tx, at seconds (already counted): its
// unused included seconds go back to its period's count, and its paid part
// becomes a counted run, voice:<id>, ending in the period it opened in. All
// of it commits together or not at all.
func settleVoice(ctx context.Context, tx pgx.Tx, h *VoiceHold, seconds int64, now time.Time) error {
	u := h.UseOf(seconds)
	at := now.UTC()
	tag, err := tx.Exec(ctx, `UPDATE cloud_meta.voice_holds SET settled_at = $2, seconds = $3, credits = $4
		 WHERE id = $1 AND settled_at IS NULL`, h.ID, at, u.Seconds, u.Credits)
	if err != nil {
		return fmt.Errorf("meter: settle voice hold: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrVoiceHoldSettled
	}
	if back := h.IncludedSeconds - u.Included; back > 0 {
		if _, err := tx.Exec(ctx, `UPDATE cloud_meta.voice_included SET used_seconds = GREATEST(used_seconds - $3, 0)
			 WHERE tenant_id = $1 AND period_start = $2`, h.Tenant, h.PeriodStart, back); err != nil {
			return fmt.Errorf("meter: give back included voice: %w", err)
		}
	}
	if u.Credits > 0 {
		started, ended := voiceRunTimes(*h, u.Seconds)
		if _, err := tx.Exec(ctx, `
			INSERT INTO cloud_meta.billable_runs (tenant_id, run_id, agent_id, runtime_agent, trigger, source, requester_kind,
			       asked_by, started_at, ended_at, cost_micro_usd, counted, credits)
			VALUES ($1, $2, $3, $4, 'voice', 'call', 'member', $5, $6, $7, 0, TRUE, $8)`,
			h.Tenant, VoiceRunID(h.ID), h.Agent, h.Taf, h.Subject, started, ended, u.Credits); err != nil {
			return fmt.Errorf("meter: keep voice run: %w", err)
		}
	}
	h.Settled, h.Seconds, h.Credits = &at, u.Seconds, u.Credits
	return nil
}

// VoiceRunID is the run a hold's paid part is kept as.
func VoiceRunID(holdID string) string { return "voice:" + holdID }

// voiceRunTimes are when a settled call's run started and ended: from its
// opening, for its seconds, never past the end of the period it opened in.
func voiceRunTimes(h VoiceHold, seconds int64) (time.Time, time.Time) {
	last := h.PeriodEnd.Add(-time.Millisecond)
	started := h.Made
	if h.Opened != nil {
		started = *h.Opened
	}
	started = minTime(started, last)
	return started, minTime(started.Add(time.Duration(seconds)*time.Second), last)
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// SweepVoiceHolds settles the holds no check has reached for VoiceStale at
// now (or, with none, since they were made or opened), each at
// SweptSeconds: a call whose relay or tafs cloud went away. It returns how
// many it settled. A hold it can't settle doesn't stop the others: its error
// is returned with theirs once all were tried.
func (p *Postgres) SweepVoiceHolds(ctx context.Context, now time.Time) (int, error) {
	rows, err := p.pool.Query(ctx, `SELECT id FROM cloud_meta.voice_holds
		 WHERE settled_at IS NULL AND COALESCE(last_check_at, opened_at, made_at) < $1
		 ORDER BY made_at LIMIT 500`, now.Add(-VoiceStale).UTC())
	if err != nil {
		return 0, fmt.Errorf("meter: stale voice holds: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, fmt.Errorf("meter: stale voice holds: %w", err)
	}
	n := 0
	var errs []error
	for _, id := range ids {
		if err := p.sweepOne(ctx, id, now); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

func (p *Postgres) sweepOne(ctx context.Context, id string, now time.Time) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("meter: sweep voice hold: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	h, err := scanVoiceHold(tx.QueryRow(ctx, `SELECT `+voiceHoldColumns+` FROM cloud_meta.voice_holds
		 WHERE id = $1 AND settled_at IS NULL FOR UPDATE SKIP LOCKED`, id))
	if errors.Is(err, ErrVoiceHoldNotFound) {
		return nil // settled meanwhile, or being settled
	}
	if err != nil {
		return fmt.Errorf("meter: sweep voice hold: %w", err)
	}
	if err := settleVoice(ctx, tx, &h, h.SweptSeconds(now), now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PruneVoice deletes the holds settled more than VoiceHoldKept before now,
// and the periods' counts that started more than VoicePeriodKept before.
func (p *Postgres) PruneVoice(ctx context.Context, now time.Time) error {
	if _, err := p.pool.Exec(ctx, `DELETE FROM cloud_meta.voice_holds WHERE settled_at < $1`, now.Add(-VoiceHoldKept).UTC()); err != nil {
		return fmt.Errorf("meter: prune voice holds: %w", err)
	}
	if _, err := p.pool.Exec(ctx, `DELETE FROM cloud_meta.voice_included WHERE period_start < $1`, now.Add(-VoicePeriodKept).UTC()); err != nil {
		return fmt.Errorf("meter: prune voice periods: %w", err)
	}
	return nil
}

// heldCredits are the credits tenantID's open holds that opened in
// [from, to) hold: voice calls', hosted browser sessions' and phone lines'
// claims', and a run's settled browser seconds while its report hasn't come
// (each run rounded on its own, as it would be charged alone).
func (p *Postgres) heldCredits(ctx context.Context, tenantID string, from, to time.Time) (int64, error) {
	var held int64
	if err := onetx.Of(ctx, p.pool).QueryRow(ctx, `SELECT
		(SELECT COALESCE(SUM(held_credits), 0) FROM cloud_meta.voice_holds
		  WHERE tenant_id = $1 AND settled_at IS NULL AND period_start >= $2 AND period_start < $3)
		+ (SELECT COALESCE(SUM(held_credits), 0) FROM cloud_meta.browser_holds
		  WHERE tenant_id = $1 AND settled_at IS NULL AND period_start >= $2 AND period_start < $3)
		+ (SELECT COALESCE(SUM(held_credits), 0) FROM cloud_meta.phone_holds
		  WHERE tenant_id = $1 AND settled_at IS NULL AND period_start >= $2 AND period_start < $3)
		+ (SELECT COALESCE(SUM((rb.seconds * $4 + 59) / 60), 0) FROM cloud_meta.run_browser rb
		  WHERE rb.tenant_id = $1 AND NOT rb.alone AND rb.period_start >= $2 AND rb.period_start < $3
		    AND NOT EXISTS (SELECT 1 FROM cloud_meta.billable_runs br WHERE br.tenant_id = rb.tenant_id AND br.run_id = rb.run_id))`,
		tenantID, from.UTC(), to.UTC(), BrowserCreditsPerMinute).Scan(&held); err != nil {
		return 0, fmt.Errorf("meter: held credits: %w", err)
	}
	return held, nil
}
