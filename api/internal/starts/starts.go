// Package starts keeps which tafs wait for their person's Start. A taf made
// waiting can be practised with, and nothing it calls is sent until the person
// starts it, once, for good. KIFF holds this itself: what the caller says of a
// call only ever makes it stricter. An agent never made waiting has no record,
// and that is an answer: it runs, as every agent made before this does.
package starts

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/pgschema"
)

// ErrStarted is Wait's answer for a taf its person started already: nothing
// puts it back.
var ErrStarted = errors.New("starts: started already")

// Store keeps the waits. Every method is tenant-scoped. An error means the
// answer couldn't be read, and the caller must send nothing.
type Store interface {
	// Wait makes agent wait for its Start: once, and the same again changes
	// nothing. ErrStarted when it was started.
	Wait(ctx context.Context, tenant, agent string, at time.Time) error
	// Waits says whether agent waits: false for one never made waiting.
	Waits(ctx context.Context, tenant, agent string) (bool, error)
	// Known says whether agent was ever made waiting, started since or not.
	Known(ctx context.Context, tenant, agent string) (bool, error)
	// Start lets agent run, for good. started is false when there was nothing
	// to start: never made waiting, or started already.
	Start(ctx context.Context, tenant, agent, by string, at time.Time) (started bool, err error)
}

//go:embed sql/starts.sql
var startsSQL string

// ApplySchema creates the table if absent. Run after cloud_meta.tenants exists.
func ApplySchema(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pgschema.Apply(ctx, pool, "starts/starts", startsSQL); err != nil {
		return fmt.Errorf("apply agent_starts schema: %w", err)
	}
	return nil
}

// PostgresStore is the production Store.
type PostgresStore struct{ pool *pgxpool.Pool }

// NewPostgresStore wraps pool; the caller applies the schema.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

func (s *PostgresStore) Wait(ctx context.Context, tenant, agent string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO cloud_meta.agent_starts (tenant_id, agent_id, made_at) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, agent_id) DO UPDATE SET made_at = cloud_meta.agent_starts.made_at
		 WHERE cloud_meta.agent_starts.started_at IS NULL`, tenant, agent, at.UTC())
	if err != nil {
		return fmt.Errorf("starts: wait: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrStarted
	}
	return nil
}

func (s *PostgresStore) read(ctx context.Context, tenant, agent string) (known, waits bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT started_at IS NULL FROM cloud_meta.agent_starts WHERE tenant_id = $1 AND agent_id = $2`, tenant, agent).Scan(&waits)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("starts: read: %w", err)
	}
	return true, waits, nil
}

func (s *PostgresStore) Waits(ctx context.Context, tenant, agent string) (bool, error) {
	_, waits, err := s.read(ctx, tenant, agent)
	return waits, err
}

func (s *PostgresStore) Known(ctx context.Context, tenant, agent string) (bool, error) {
	known, _, err := s.read(ctx, tenant, agent)
	return known, err
}

func (s *PostgresStore) Start(ctx context.Context, tenant, agent, by string, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE cloud_meta.agent_starts SET started_at = $3, started_by = $4
		 WHERE tenant_id = $1 AND agent_id = $2 AND started_at IS NULL`, tenant, agent, at.UTC(), by)
	if err != nil {
		return false, fmt.Errorf("starts: start: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// MemoryStore is the in-process Store.
type MemoryStore struct {
	mu sync.Mutex
	m  map[[2]string]bool // whether it waits
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[[2]string]bool{}} }

func (s *MemoryStore) Wait(_ context.Context, tenant, agent string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if waits, known := s.m[[2]string{tenant, agent}]; known && !waits {
		return ErrStarted
	}
	s.m[[2]string{tenant, agent}] = true
	return nil
}

func (s *MemoryStore) Waits(_ context.Context, tenant, agent string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[[2]string{tenant, agent}], nil
}

func (s *MemoryStore) Known(_ context.Context, tenant, agent string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, known := s.m[[2]string{tenant, agent}]
	return known, nil
}

func (s *MemoryStore) Start(_ context.Context, tenant, agent, _ string, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := [2]string{tenant, agent}
	waits := s.m[k]
	if waits {
		s.m[k] = false
	}
	return waits, nil
}
