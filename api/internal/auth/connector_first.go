package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// PlanqueKeyLabel is the label of the connector key planque keeps, whoever made it: an app, or KIFF at a device's signature.
const PlanqueKeyLabel = "planque"

// ErrConnectorBefore is InsertFirstConnector's answer when the account has had a connector key: nothing was inserted.
var ErrConnectorBefore = errors.New("auth: the account has had a connector key")

// FirstConnectorStore makes an account's first connector key.
type FirstConnectorStore interface {
	// InsertFirstConnector inserts r, a connector key, unless its account has one or had one: one that was used, or that
	// somebody took away (ErrConnectorBefore). One labelled as planque's that nobody ever used goes as r is inserted: planque
	// never got it, since it asks who a key is before it keeps it. The check and the insert are one step, so an account never
	// has two of them.
	InsertFirstConnector(ctx context.Context, r APIKeyRecord) error
}

// lost reports a connector key made for planque that never reached it.
func (r APIKeyRecord) lost() bool {
	return r.Label == PlanqueKeyLabel && r.LastUsedAt == nil && r.RevokedAt == nil
}

func validateFirstConnector(r APIKeyRecord) error {
	if !slices.Equal(r.Roles, []string{RoleConnector}) || r.AgentID != "" {
		return errors.New("auth: not a connector key")
	}
	return validateRecordForInsert(r)
}

// InsertFirstConnector implements FirstConnectorStore.
func (s *MemoryAPIKeyStore) InsertFirstConnector(_ context.Context, r APIKeyRecord) error {
	if err := validateFirstConnector(r); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var lost []APIKeyRecord
	for _, k := range s.byID {
		switch {
		case k.Tenant != r.Tenant || !slices.Contains(k.Roles, RoleConnector):
		case !k.lost():
			return ErrConnectorBefore
		default:
			lost = append(lost, k)
		}
	}
	for _, k := range lost {
		delete(s.byID, k.ID)
		delete(s.byHash, k.KeyHash)
	}
	r.Roles = slices.Clone(r.Roles)
	s.byID[r.ID], s.byHash[r.KeyHash] = r, r.ID
	return nil
}

// InsertFirstConnector implements FirstConnectorStore. An advisory lock on the account's connector keys holds the check and
// the insert together across every API instance.
func (s *PostgresAPIKeyStore) InsertFirstConnector(ctx context.Context, r APIKeyRecord) error {
	if err := validateFirstConnector(r); err != nil {
		return err
	}
	roles, err := json.Marshal(r.Roles)
	if err != nil {
		return fmt.Errorf("marshal roles: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('api_keys/' || $1 || '/connector', 0))`, r.Tenant); err != nil {
		return fmt.Errorf("lock the connector keys: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cloud_meta.api_keys WHERE tenant_id = $1 AND roles ? $2 AND label = $3 AND last_used_at IS NULL AND revoked_at IS NULL`,
		r.Tenant, RoleConnector, PlanqueKeyLabel); err != nil {
		return fmt.Errorf("end a connector key nobody got: %w", err)
	}
	var before bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cloud_meta.api_keys WHERE tenant_id = $1 AND roles ? $2)`, r.Tenant, RoleConnector).Scan(&before); err != nil {
		return fmt.Errorf("read the connector keys: %w", err)
	}
	if before {
		return ErrConnectorBefore
	}
	if _, err := tx.Exec(ctx, sqlInsertAPIKey,
		r.ID, r.Tenant, r.Subject, r.Label, roles, r.DomainID, r.AgentID, r.Environment, r.HexHash(), r.CreatedAt, r.ExpiresAt); err != nil {
		return fmt.Errorf("insert api key: %w", err)
	}
	return tx.Commit(ctx)
}
