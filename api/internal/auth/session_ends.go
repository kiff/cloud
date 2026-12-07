package auth

import (
	"context"
	"sort"
	"time"
)

// SessionEnds finds the ended sessions the account's app backend hasn't been
// told about yet (alert.SessionEnded), and marks them told. It reads the
// session records themselves, so every way a session ends is told the same
// way: signed out, its device removed, the person or the account removed,
// or past its expiry, including a way added later.
type SessionEnds interface {
	// EndsToTell returns at most limit sessions a device signed in, never a
	// voice call's, whose end is at or before now and after they were last
	// told, the earliest end first.
	EndsToTell(ctx context.Context, now time.Time, limit int) ([]DeveloperSession, error)
	// MarkEndsTold marks the sessions told as of at.
	MarkEndsTold(ctx context.Context, ids []string, at time.Time) error
}

// EndedAt is when the session ended: revoked, or its expiry, whichever came
// first. Zero for a session that has neither.
func (s DeveloperSession) EndedAt() time.Time {
	end := s.ExpiresAt
	if s.RevokedAt != nil && (end.IsZero() || s.RevokedAt.Before(end)) {
		end = *s.RevokedAt
	}
	return end
}

// tellsEnd reports whether a session's end is told: a session a device
// signed in, the only kind whose id an app backend records.
func (s DeveloperSession) tellsEnd() bool {
	return s.Purpose == "" && (s.DeviceID != "" || len(s.DevicePublicKey) > 0)
}

// EndsToTell implements SessionEnds.
func (s *MemoryDeveloperSessionStore) EndsToTell(_ context.Context, now time.Time, limit int) ([]DeveloperSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []DeveloperSession
	for _, sess := range s.byID {
		end := sess.EndedAt()
		if !sess.tellsEnd() || end.IsZero() || end.After(now) {
			continue
		}
		if told, ok := s.endTold[sess.ID]; ok && !told.Before(end) {
			continue
		}
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].EndedAt(), out[j].EndedAt(); !a.Equal(b) {
			return a.Before(b)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// MarkEndsTold implements SessionEnds.
func (s *MemoryDeveloperSessionStore) MarkEndsTold(_ context.Context, ids []string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.endTold == nil {
		s.endTold = map[string]time.Time{}
	}
	for _, id := range ids {
		if _, ok := s.byID[id]; ok {
			s.endTold[id] = at
		}
	}
	return nil
}

// sessionEnd is a session's end as SQL reads it, the same as EndedAt.
const sessionEnd = `LEAST(COALESCE(revoked_at, 'infinity'::timestamptz), expires_at)`

// sqlSessionEndsToTell reads the partial index developer_sessions_end_untold_idx:
// its predicate is repeated here word for word so the planner uses it.
const sqlSessionEndsToTell = `
SELECT id, tenant_id, subject, expires_at, revoked_at, COALESCE(device_id, ''), device_public_key
FROM cloud_meta.developer_sessions
WHERE purpose = '' AND (device_id IS NOT NULL OR device_public_key IS NOT NULL)
  AND (end_told_at IS NULL OR end_told_at < ` + sessionEnd + `)
  AND ` + sessionEnd + ` <= $1
ORDER BY ` + sessionEnd + `, id
LIMIT $2
`

const sqlMarkSessionEndsTold = `
UPDATE cloud_meta.developer_sessions SET end_told_at = $2 WHERE id = ANY($1)
`

// EndsToTell implements SessionEnds.
func (s *PostgresDeveloperSessionStore) EndsToTell(ctx context.Context, now time.Time, limit int) ([]DeveloperSession, error) {
	rows, err := s.pool.Query(ctx, sqlSessionEndsToTell, now.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeveloperSession
	for rows.Next() {
		var sess DeveloperSession
		if err := rows.Scan(&sess.ID, &sess.Tenant, &sess.Subject, &sess.ExpiresAt, &sess.RevokedAt, &sess.DeviceID, &sess.DevicePublicKey); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// MarkEndsTold implements SessionEnds.
func (s *PostgresDeveloperSessionStore) MarkEndsTold(ctx context.Context, ids []string, at time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, sqlMarkSessionEndsTold, ids, at.UTC())
	return err
}

var (
	_ SessionEnds = (*MemoryDeveloperSessionStore)(nil)
	_ SessionEnds = (*PostgresDeveloperSessionStore)(nil)
)
