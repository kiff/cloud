package asks

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/pgschema"
)

//go:embed sql/asks.sql
var asksSQL string

// ApplySchema creates the asks tables if absent. Idempotent. Run after
// cloud_meta.tenants exists.
func ApplySchema(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pgschema.Apply(ctx, pool, "asks/asks", asksSQL); err != nil {
		return fmt.Errorf("apply asks schema: %w", err)
	}
	return nil
}

// PostgresStore is the production Store.
type PostgresStore struct{ pool *pgxpool.Pool }

// NewPostgresStore wraps pool; the caller applies the schema.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

const columns = `id, tenant_id, subject, computer_id, computer_name, phone_id, service, method, host, path, body, body_sha256, status, created_at, expires_at, ended_at, unpaired_since, moved, passed_from, once`

// selected is columns as read: an open ask its phone's answer took
// (taken_at) reads as answering.
const selected = `id, tenant_id, subject, computer_id, computer_name, phone_id, service, method, host, path, body, body_sha256,
	CASE WHEN status = 'open' AND taken_at IS NOT NULL THEN 'answering' ELSE status END, created_at, expires_at, ended_at, unpaired_since, moved, COALESCE(came_to, ''), COALESCE(passed_from, ''), once, told`

func scan(row pgx.Row) (Ask, error) {
	var a Ask
	err := row.Scan(&a.ID, &a.Tenant, &a.Subject, &a.Computer, &a.ComputerName, &a.Phone, &a.Service, &a.Method, &a.Host, &a.Path,
		&a.Body, &a.BodySHA256, &a.Status, &a.CreatedAt, &a.ExpiresAt, &a.EndedAt, &a.UnpairedSince, &a.Moved, &a.CameTo, &a.From, &a.Once, &a.Told)
	return a, err
}

// sqlExpire ends one account's open asks past their time as expired, at
// their time, with their bodies deleted; sqlExpireAsk one ask's, for a read
// by its id. Never another account's rows, so no call locks them.
const (
	sqlExpire = `
UPDATE cloud_meta.device_asks SET status = 'expired', ended_at = expires_at, body = NULL
WHERE status = 'open' AND expires_at <= $1 AND tenant_id = $2`
	sqlExpireAsk = `
UPDATE cloud_meta.device_asks SET status = 'expired', ended_at = expires_at, body = NULL
WHERE status = 'open' AND expires_at <= $1 AND id = $2`
)

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func expire(ctx context.Context, db execer, now time.Time, tenant string) error {
	if _, err := db.Exec(ctx, sqlExpire, now.UTC(), tenant); err != nil {
		return fmt.Errorf("expire asks: %w", err)
	}
	return nil
}

func expireAsk(ctx context.Context, db execer, now time.Time, id string) error {
	if _, err := db.Exec(ctx, sqlExpireAsk, now.UTC(), id); err != nil {
		return fmt.Errorf("expire ask: %w", err)
	}
	return nil
}

// sqlMisses are a computer's declined and expired asks since its pause was
// last lifted.
const sqlMisses = `
SELECT a.ended_at FROM cloud_meta.device_asks a
LEFT JOIN cloud_meta.device_ask_pauses p ON p.tenant_id = a.tenant_id AND p.computer_id = a.computer_id
WHERE a.tenant_id = $1 AND a.computer_id = $2 AND a.status IN ('declined', 'expired', 'cancelled')
  AND (p.lifted_at IS NULL OR a.ended_at > p.lifted_at)`

func paused(ctx context.Context, db pgx.Tx, tenant, computer string) (bool, error) {
	rows, err := db.Query(ctx, sqlMisses, tenant, computer)
	if err != nil {
		return false, fmt.Errorf("read misses: %w", err)
	}
	misses, err := pgx.CollectRows(rows, pgx.RowTo[time.Time])
	if err != nil {
		return false, fmt.Errorf("read misses: %w", err)
	}
	return pausedBy(misses), nil
}

// sqlUnpaired are a person's asks from computers nobody paired: whether one is
// open, and the ends of the misses since the phone last signed one or lifted
// the pause.
const sqlUnpaired = `
WITH theirs AS (
	SELECT status, ended_at FROM cloud_meta.device_asks
	WHERE tenant_id = $1 AND subject = $2 AND unpaired_since IS NOT NULL AND NOT moved
), since AS (
	SELECT GREATEST(
		(SELECT max(ended_at) FROM theirs WHERE status = 'done'),
		(SELECT lifted_at FROM cloud_meta.device_ask_pauses WHERE tenant_id = $1 AND computer_id = $3)) AS at
)
SELECT EXISTS (SELECT 1 FROM theirs WHERE status = 'open'),
	ARRAY(SELECT t.ended_at FROM theirs t, since s
		WHERE t.status IN ('declined', 'expired', 'cancelled') AND (s.at IS NULL OR t.ended_at > s.at))`

func unpaired(ctx context.Context, db pgx.Tx, tenant, subject string, now time.Time) error {
	var open bool
	var misses []time.Time
	if err := db.QueryRow(ctx, sqlUnpaired, tenant, subject, UnpairedPause(subject)).Scan(&open, &misses); err != nil {
		return fmt.Errorf("read a person's unpaired asks: %w", err)
	}
	if open {
		return ErrOpen
	}
	return unpairedHeld(misses, now)
}

func (s *PostgresStore) Open(ctx context.Context, a Ask, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := expire(ctx, tx, now, a.Tenant); err != nil {
			return err
		}
		// One computer's asks, one at a time: the pause check and the insert
		// under one lock. A person's unpaired computers share one.
		lock := a.Computer
		if a.counted() {
			lock = UnpairedPause(a.Subject)
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('device_asks/' || $1 || '/' || $2))`, a.Tenant, lock); err != nil {
			return fmt.Errorf("lock asks: %w", err)
		}
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.device_asks WHERE tenant_id = $1 AND computer_id = $2 AND status = 'open')`,
			a.Tenant, a.Computer).Scan(&open); err != nil {
			return fmt.Errorf("read open asks: %w", err)
		}
		if open {
			return ErrOpen
		}
		if a.From != "" {
			if went, err := wentOn(ctx, tx, a.From, a.Tenant, a.Computer); err != nil {
				return err
			} else if went {
				return ErrWentOn
			}
		}
		if a.counted() {
			if err := waited(a, unpaired(ctx, tx, a.Tenant, a.Subject, now)); err != nil {
				return err
			}
		} else if p, err := paused(ctx, tx, a.Tenant, a.Computer); err != nil {
			return err
		} else if p {
			return ErrPaused
		}
		var stale int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.device_asks WHERE tenant_id = $1 AND computer_id = $2 AND status = 'stale' AND ended_at > $3`,
			a.Tenant, a.Computer, now.UTC().Add(-StaleWindow)).Scan(&stale); err != nil {
			return fmt.Errorf("read stale asks: %w", err)
		}
		if stale >= StaleCap {
			return ErrStaleCapped
		}
		if a.Rests > 0 {
			if err := waited(a, rests(ctx, tx, a, now)); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO cloud_meta.device_asks (`+columns+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'open', $13, $14, NULL, $15, $16, NULLIF($17, ''), $18)`,
			a.ID, a.Tenant, a.Subject, a.Computer, a.ComputerName, a.Phone, a.Service, a.Method, a.Host, a.Path, a.Body, a.BodySHA256,
			a.CreatedAt.UTC(), a.ExpiresAt.UTC(), a.UnpairedSince, a.Moved, a.From, a.Once)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrOpen
		}
		if err != nil {
			return fmt.Errorf("insert ask: %w", err)
		}
		return nil
	})
}

// wentOn is WentOn, in Open's own transaction or by itself.
func wentOn(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, id, tenant, computer string) (went bool, err error) {
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.device_asks
		WHERE tenant_id = $1 AND computer_id = $2 AND passed_from = $3)`, tenant, computer, id).Scan(&went); err != nil {
		return false, fmt.Errorf("read whether an ask went on: %w", err)
	}
	return went, nil
}

func (s *PostgresStore) WentOn(ctx context.Context, id, tenant, computer string) (bool, error) {
	return wentOn(ctx, s.pool, id, tenant, computer)
}

// rests is whether a, an act of one thing at a time, may be asked now, under a lock of that thing: two computers ask for it one
// after the other.
func rests(ctx context.Context, tx pgx.Tx, a Ask, now time.Time) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('device_asks_of/' || $1 || '/' || $2 || ' ' || $3 || ' ' || $4))`, a.Tenant, a.Service, a.Method, a.Path); err != nil {
		return fmt.Errorf("lock asks of a thing: %w", err)
	}
	var open bool
	var missed *time.Time
	if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(status = 'open'), false),
			max(ended_at) FILTER (WHERE status IN ('declined', 'expired', 'cancelled') AND computer_id = $5 AND body_sha256 = $6)
		FROM cloud_meta.device_asks WHERE tenant_id = $1 AND service = $2 AND method = $3 AND path = $4 AND (status = 'open' OR ended_at > $7)`,
		a.Tenant, a.Service, a.Method, a.Path, a.Computer, a.BodySHA256, now.UTC().Add(-a.Rests)).Scan(&open, &missed); err != nil {
		return fmt.Errorf("read asks of a thing: %w", err)
	}
	if open {
		return ErrOpenElsewhere
	}
	if missed != nil {
		return &WaitError{Until: missed.Add(a.Rests).UTC(), Same: true}
	}
	return nil
}

func (s *PostgresStore) Get(ctx context.Context, id string, now time.Time) (Ask, error) {
	if err := expireAsk(ctx, s.pool, now, id); err != nil {
		return Ask{}, err
	}
	a, err := scan(s.pool.QueryRow(ctx, `SELECT `+selected+` FROM cloud_meta.device_asks WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Ask{}, ErrNotFound
	}
	if err != nil {
		return Ask{}, fmt.Errorf("read ask: %w", err)
	}
	return a, nil
}

func (s *PostgresStore) OpenFor(ctx context.Context, tenant, phone string, now time.Time) ([]Ask, error) {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+selected+` FROM cloud_meta.device_asks
		WHERE tenant_id = $1 AND phone_id = $2 AND status = 'open' AND taken_at IS NULL ORDER BY created_at, id`, tenant, phone)
	if err != nil {
		return nil, fmt.Errorf("read open asks: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ask, error) { return scan(r) })
	if err != nil {
		return nil, fmt.Errorf("read open asks: %w", err)
	}
	return out, nil
}

func (s *PostgresStore) Decline(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return Ask{}, err
	}
	a, err := scan(s.pool.QueryRow(ctx, `UPDATE cloud_meta.device_asks SET status = 'declined', ended_at = $4, body = NULL
		WHERE id = $1 AND tenant_id = $2 AND phone_id = $3 AND status = 'open' AND taken_at IS NULL RETURNING `+selected, id, tenant, phone, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id, now)
		if gerr != nil || cur.Tenant != tenant || cur.Phone != phone {
			return Ask{}, ErrNotFound
		}
		return cur, ErrNotOpen
	}
	if err != nil {
		return Ask{}, fmt.Errorf("decline ask: %w", err)
	}
	return a, nil
}

func (s *PostgresStore) Stale(ctx context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return Ask{}, err
	}
	a, err := scan(s.pool.QueryRow(ctx, `UPDATE cloud_meta.device_asks SET status = 'stale', ended_at = $4, body = NULL
		WHERE id = $1 AND tenant_id = $2 AND phone_id = $3 AND status = 'open' AND taken_at IS NULL AND service = 'planque' RETURNING `+selected, id, tenant, phone, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id, now)
		if gerr != nil || cur.Tenant != tenant || cur.Phone != phone {
			return Ask{}, ErrNotFound
		}
		return cur, ErrNotOpen
	}
	if err != nil {
		return Ask{}, fmt.Errorf("stale ask: %w", err)
	}
	return a, nil
}

func (s *PostgresStore) Close(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error) {
	if err := expireAsk(ctx, s.pool, now, id); err != nil {
		return Ask{}, false, err
	}
	var a Ask
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		a, err = scan(tx.QueryRow(ctx, `UPDATE cloud_meta.device_asks SET status = 'done', ended_at = $6, body = NULL
		WHERE id = $1 AND phone_id = $2 AND status = 'open' AND method = $3 AND path = $4 AND body_sha256 = $5 RETURNING `+selected,
			id, phone, method, path, bodySHA256, now.UTC()))
		if err != nil || !a.keeps() {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO cloud_meta.device_ask_phones (tenant_id, computer_id, phone_id, answered_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, computer_id) DO UPDATE SET phone_id = EXCLUDED.phone_id, answered_at = EXCLUDED.answered_at`, a.Tenant, a.Computer, a.Phone, now.UTC())
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id, now)
		if gerr != nil || cur.Phone != phone {
			return Ask{}, false, ErrNotFound
		}
		return cur, false, nil
	}
	if err != nil {
		return Ask{}, false, fmt.Errorf("close ask: %w", err)
	}
	return a, true, nil
}

func (s *PostgresStore) Acting(ctx context.Context, id, service string, slipSum []byte) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE cloud_meta.device_asks SET came_to = 'acting', slip_sha256 = $3
		WHERE id = $1 AND service = $2 AND status = 'done' AND came_to IS NULL`, id, service, slipSum)
	if err != nil {
		return false, fmt.Errorf("mark an ask's act: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *PostgresStore) CameTo(ctx context.Context, id, tenant, service string, slipSum []byte, cameTo string, now time.Time) (bool, error) {
	wrote := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var kept []byte
		err := tx.QueryRow(ctx, `SELECT slip_sha256 FROM cloud_meta.device_asks
			WHERE id = $1 AND tenant_id = $2 AND service = $3 AND status = 'done' AND came_to = 'acting' AND ended_at > $4 FOR UPDATE`,
			id, tenant, service, now.Add(-ActingFor).UTC()).Scan(&kept)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !sameSlip(kept, slipSum) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE cloud_meta.device_asks SET came_to = $2, slip_sha256 = NULL WHERE id = $1`, id, cameTo)
		wrote = err == nil
		return err
	})
	if err != nil {
		return false, fmt.Errorf("write what an ask's act came to: %w", err)
	}
	return wrote, nil
}

func (s *PostgresStore) AnsweredBy(ctx context.Context, tenant, computer string) (string, time.Time, error) {
	var phone string
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT phone_id, answered_at FROM cloud_meta.device_ask_phones WHERE tenant_id = $1 AND computer_id = $2`, tenant, computer).Scan(&phone, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, ErrNotFound
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("read a computer's phone: %w", err)
	}
	return phone, at, nil
}

func (s *PostgresStore) SetTold(ctx context.Context, id, tenant string, told bool) error {
	if _, err := s.pool.Exec(ctx, `UPDATE cloud_meta.device_asks SET told = $3 WHERE id = $1 AND tenant_id = $2 AND ($3 OR told IS NULL)`, id, tenant, told); err != nil {
		return fmt.Errorf("keep whether a phone was told: %w", err)
	}
	return nil
}

func (s *PostgresStore) EndFor(ctx context.Context, tenant, device string, now time.Time) ([]Ask, error) {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `UPDATE cloud_meta.device_asks SET status = 'ended', ended_at = $3, body = NULL
		WHERE tenant_id = $1 AND status = 'open' AND (computer_id = $2 OR phone_id = $2) RETURNING `+selected, tenant, device, now.UTC())
	if err != nil {
		return nil, fmt.Errorf("end asks: %w", err)
	}
	ended, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Ask, error) { return scan(row) })
	if err != nil {
		return nil, fmt.Errorf("end asks: %w", err)
	}
	return ended, nil
}

func (s *PostgresStore) Paused(ctx context.Context, tenant, computer string, now time.Time) (bool, error) {
	var out bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := expire(ctx, tx, now, tenant); err != nil {
			return err
		}
		if subject, ok := unpairedSubject(computer); ok {
			err := unpaired(ctx, tx, tenant, subject, now)
			var wait *WaitError
			out = errors.Is(err, ErrPaused)
			if out || errors.Is(err, ErrOpen) || errors.As(err, &wait) {
				return nil
			}
			return err
		}
		var err error
		out, err = paused(ctx, tx, tenant, computer)
		return err
	})
	return out, err
}

func (s *PostgresStore) LiftPause(ctx context.Context, tenant, computer string, now time.Time) error {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO cloud_meta.device_ask_pauses (tenant_id, computer_id, lifted_at) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, computer_id) DO UPDATE SET lifted_at = EXCLUDED.lifted_at`, tenant, computer, now.UTC())
	if err != nil {
		return fmt.Errorf("lift ask pause: %w", err)
	}
	return nil
}

func (s *PostgresStore) Cancel(ctx context.Context, id, tenant, computer string, now time.Time) (Ask, error) {
	if err := expire(ctx, s.pool, now, tenant); err != nil {
		return Ask{}, err
	}
	a, err := scan(s.pool.QueryRow(ctx, `UPDATE cloud_meta.device_asks SET status = 'cancelled', ended_at = $4, body = NULL
		WHERE id = $1 AND tenant_id = $2 AND computer_id = $3 AND status = 'open' AND taken_at IS NULL RETURNING `+selected, id, tenant, computer, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id, now)
		if gerr != nil || cur.Tenant != tenant || cur.Computer != computer {
			return Ask{}, ErrNotFound
		}
		return cur, ErrNotOpen
	}
	if err != nil {
		return Ask{}, fmt.Errorf("cancel ask: %w", err)
	}
	return a, nil
}

func (s *PostgresStore) Take(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error) {
	if err := expireAsk(ctx, s.pool, now, id); err != nil {
		return Ask{}, false, err
	}
	a, err := scan(s.pool.QueryRow(ctx, `UPDATE cloud_meta.device_asks SET taken_at = $6
		WHERE id = $1 AND phone_id = $2 AND status = 'open' AND taken_at IS NULL AND method = $3 AND path = $4 AND body_sha256 = $5
		RETURNING `+selected, id, phone, method, path, bodySHA256, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		cur, gerr := s.Get(ctx, id, now)
		if gerr != nil || cur.Phone != phone {
			return Ask{}, false, ErrNotFound
		}
		return cur, false, nil
	}
	if err != nil {
		return Ask{}, false, fmt.Errorf("take ask: %w", err)
	}
	return a, true, nil
}

func (s *PostgresStore) Release(ctx context.Context, id, phone string, now time.Time) error {
	if err := expireAsk(ctx, s.pool, now, id); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `UPDATE cloud_meta.device_asks SET taken_at = NULL WHERE id = $1 AND phone_id = $2 AND status = 'open'`,
		id, phone); err != nil {
		return fmt.Errorf("release ask: %w", err)
	}
	return nil
}
