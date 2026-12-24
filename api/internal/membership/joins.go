package membership

import (
	"context"
	"sort"
	"time"
)

// Join is a person's coming into an account that already had somebody: when
// their membership last became active.
type Join struct {
	ID       string // the membership's
	TenantID string
	Subject  string
	JoinedAt time.Time
}

// Joins finds the people who came into an account and whom its app backend
// hasn't been told about yet (alert.MemberJoined), and marks them told. It
// reads the membership records themselves, and the store that writes them
// notes when one becomes active, so every way in is told the same way: an
// invitation accepted, a suspended person let back in, and a way added
// later. An account's first person isn't told: nobody was there before them.
type Joins interface {
	// JoinsToTell returns at most limit joins not told yet, the earliest
	// first. Someone removed since they came in is told too.
	JoinsToTell(ctx context.Context, limit int) ([]Join, error)
	// MarkJoinsTold marks these joins told. Someone who came in again since
	// they were read is still to be told.
	MarkJoinsTold(ctx context.Context, told []Join) error
}

// JoinsToTell implements Joins.
func (s *MemoryStore) JoinsToTell(_ context.Context, limit int) ([]Join, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Join
	for _, m := range s.state.members {
		at, ok := s.state.joined[m.ID]
		if !ok || !s.state.joinTold[m.ID].Before(at) {
			continue
		}
		out = append(out, Join{ID: m.ID, TenantID: m.TenantID, Subject: m.Subject, JoinedAt: at})
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].JoinedAt, out[j].JoinedAt; !a.Equal(b) {
			return a.Before(b)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// MarkJoinsTold implements Joins.
func (s *MemoryStore) MarkJoinsTold(_ context.Context, told []Join) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range told {
		s.state.joinTold[j.ID] = j.JoinedAt
	}
	return nil
}

// sqlJoinsToTell reads the partial index tenant_memberships_join_untold_idx:
// its predicate is repeated here word for word so the planner uses it.
const sqlJoinsToTell = `
SELECT id, tenant_id, subject, joined_at
FROM cloud_meta.tenant_memberships
WHERE joined_at IS NOT NULL AND (join_told_at IS NULL OR join_told_at < joined_at)
ORDER BY joined_at, id
LIMIT $1
`

const sqlMarkJoinsTold = `
UPDATE cloud_meta.tenant_memberships m SET join_told_at = t.joined_at
FROM unnest($1::text[], $2::timestamptz[]) AS t(id, joined_at)
WHERE m.id = t.id
`

// JoinsToTell implements Joins.
func (s *PostgresStore) JoinsToTell(ctx context.Context, limit int) ([]Join, error) {
	rows, err := s.pool.Query(ctx, sqlJoinsToTell, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Join
	for rows.Next() {
		var j Join
		if err := rows.Scan(&j.ID, &j.TenantID, &j.Subject, &j.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// MarkJoinsTold implements Joins.
func (s *PostgresStore) MarkJoinsTold(ctx context.Context, told []Join) error {
	if len(told) == 0 {
		return nil
	}
	ids, ats := make([]string, len(told)), make([]time.Time, len(told))
	for i, j := range told {
		ids[i], ats[i] = j.ID, j.JoinedAt
	}
	_, err := s.pool.Exec(ctx, sqlMarkJoinsTold, ids, ats)
	return err
}

var (
	_ Joins = (*MemoryStore)(nil)
	_ Joins = (*PostgresStore)(nil)
)
