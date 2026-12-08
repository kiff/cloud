package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrAgentHasKey is InsertOnlyKey's answer when the record's agent already
// holds a live key: nothing was inserted.
var ErrAgentHasKey = errors.New("auth: the agent already holds a live key")

// AgentKeyStore answers for one agent's keys, and mints an agent's only key.
// Setup holds one key (SetupAgentID): a draft for it is claimed with
// InsertOnlyKey, and whether it ever held one decides whether its phone may
// submit its no_tools draft on the device key alone.
type AgentKeyStore interface {
	// AgentKeys says whether agent holds a live key in tenant, and whether it
	// ever held one, a revoked key included.
	AgentKeys(ctx context.Context, tenant, agent string) (live, ever bool, err error)
	// InsertOnlyKey inserts r unless r's agent already holds a live key in
	// r's tenant: then ErrAgentHasKey, and nothing is inserted. The check and
	// the insert are one step, so two at once mint one key.
	InsertOnlyKey(ctx context.Context, r APIKeyRecord) error
}

// AgentKeys implements AgentKeyStore.
func (s *MemoryAPIKeyStore) AgentKeys(_ context.Context, tenant, agent string) (live, ever bool, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	live, ever = s.agentKeysLocked(tenant, agent)
	return live, ever, nil
}

func (s *MemoryAPIKeyStore) agentKeysLocked(tenant, agent string) (live, ever bool) {
	for _, r := range s.byID {
		if r.Tenant != tenant || r.AgentID != agent {
			continue
		}
		ever = true
		if r.RevokedAt == nil {
			live = true
		}
	}
	return live, ever
}

// InsertOnlyKey implements AgentKeyStore.
func (s *MemoryAPIKeyStore) InsertOnlyKey(_ context.Context, r APIKeyRecord) error {
	if err := validateRecordForInsert(r); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if live, _ := s.agentKeysLocked(r.Tenant, r.AgentID); live {
		return ErrAgentHasKey
	}
	if _, dup := s.byID[r.ID]; dup {
		return fmt.Errorf("%w: id %q", ErrAPIKeyDuplicate, r.ID)
	}
	if _, dup := s.byHash[r.KeyHash]; dup {
		return fmt.Errorf("%w: hash collision", ErrAPIKeyDuplicate)
	}
	r.Roles = append([]string(nil), r.Roles...)
	s.byID[r.ID] = r
	s.byHash[r.KeyHash] = r.ID
	return nil
}

const sqlAgentKeys = `
SELECT COALESCE(bool_or(revoked_at IS NULL), false), count(*) > 0
FROM cloud_meta.api_keys
WHERE tenant_id = $1 AND agent_id = $2
`

// AgentKeys implements AgentKeyStore.
func (s *PostgresAPIKeyStore) AgentKeys(ctx context.Context, tenant, agent string) (live, ever bool, err error) {
	if err := s.pool.QueryRow(ctx, sqlAgentKeys, tenant, agent).Scan(&live, &ever); err != nil {
		return false, false, fmt.Errorf("read the agent's keys: %w", err)
	}
	return live, ever, nil
}

// InsertOnlyKey implements AgentKeyStore. A transaction-scoped advisory lock
// on the tenant and agent holds the check and the insert together across
// every API instance: a second claim waits, then finds the first one's key.
func (s *PostgresAPIKeyStore) InsertOnlyKey(ctx context.Context, r APIKeyRecord) error {
	if err := validateRecordForInsert(r); err != nil {
		return err
	}
	rolesJSON, err := json.Marshal(r.Roles)
	if err != nil {
		return fmt.Errorf("marshal roles: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('api_keys/' || $1 || '/' || $2, 0))`, r.Tenant, r.AgentID); err != nil {
		return fmt.Errorf("lock the agent's keys: %w", err)
	}
	var live bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.api_keys WHERE tenant_id = $1 AND agent_id = $2 AND revoked_at IS NULL)`, r.Tenant, r.AgentID).Scan(&live); err != nil {
		return fmt.Errorf("read the agent's keys: %w", err)
	}
	if live {
		return ErrAgentHasKey
	}
	if _, err := tx.Exec(ctx, sqlInsertAPIKey,
		r.ID, r.Tenant, r.Subject, r.Label, rolesJSON, r.DomainID, r.AgentID, r.Environment, r.HexHash(), r.CreatedAt, r.ExpiresAt,
	); err != nil {
		return fmt.Errorf("insert api key: %w", err)
	}
	return tx.Commit(ctx)
}
