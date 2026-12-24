package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// PlanqueKeyLabel is the label of the connector key planque keeps, whoever made it: an app, or KIFF at a device's signature.
const PlanqueKeyLabel = "planque"

// PlanqueKeyLostLabel is the label of one made for planque that it never received, once another was made in its place. Its row
// stays, ended.
const PlanqueKeyLostLabel = "planque, never received"

// ErrConnectorJustMade is InsertFirstConnector's answer while one made for planque a moment ago may still be on its way to it:
// nothing was inserted.
var ErrConnectorJustMade = errors.New("auth: a connector key was just made for the account")

// ErrConnectorBefore is InsertFirstConnector's answer when the account has had a connector key: nothing was inserted.
var ErrConnectorBefore = errors.New("auth: the account has had a connector key")

// FirstConnectorStore makes an account's first connector key.
type FirstConnectorStore interface {
	// InsertFirstConnector inserts r, a connector key, unless its account has one or had one: one that was used, or that
	// somebody took away (ErrConnectorBefore). One labelled as planque's that nobody ever used ends as r is inserted, and its
	// row is kept (PlanqueKeyLostLabel): planque never got it, since it asks who a key is before it keeps it. One made since
	// onItsWay may be with planque in a moment, so nothing is inserted beside it (ErrConnectorJustMade). The check and the
	// insert are one step, so an account never has two of them. It answers with the ids of those it ended.
	InsertFirstConnector(ctx context.Context, r APIKeyRecord, onItsWay time.Time) (ended []string, err error)
}

// lost reports a connector key made for planque that never reached it.
func (r APIKeyRecord) lost() bool {
	return r.Label == PlanqueKeyLabel && r.LastUsedAt == nil && r.RevokedAt == nil
}

// ended reports one that another was made in the place of.
func (r APIKeyRecord) ended() bool {
	return r.Label == PlanqueKeyLostLabel && r.LastUsedAt == nil && r.RevokedAt != nil
}

func validateFirstConnector(r APIKeyRecord) error {
	if !slices.Equal(r.Roles, []string{RoleConnector}) || r.AgentID != "" {
		return errors.New("auth: not a connector key")
	}
	return validateRecordForInsert(r)
}

// InsertFirstConnector implements FirstConnectorStore.
func (s *MemoryAPIKeyStore) InsertFirstConnector(_ context.Context, r APIKeyRecord, onItsWay time.Time) ([]string, error) {
	if err := validateFirstConnector(r); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var lost []string
	for _, k := range s.byID {
		switch {
		case k.Tenant != r.Tenant || !slices.Contains(k.Roles, RoleConnector) || k.ended():
		case !k.lost():
			return nil, ErrConnectorBefore
		case !k.CreatedAt.Before(onItsWay):
			return nil, ErrConnectorJustMade
		default:
			lost = append(lost, k.ID)
		}
	}
	for _, id := range lost {
		k := s.byID[id]
		at := r.CreatedAt
		k.Label, k.RevokedAt = PlanqueKeyLostLabel, &at
		s.byID[id] = k
	}
	r.Roles = slices.Clone(r.Roles)
	s.byID[r.ID], s.byHash[r.KeyHash] = r, r.ID
	return lost, nil
}

// InsertFirstConnector implements FirstConnectorStore. An advisory lock on the account's connector keys holds the check and
// the insert together across every API instance.
func (s *PostgresAPIKeyStore) InsertFirstConnector(ctx context.Context, r APIKeyRecord, onItsWay time.Time) ([]string, error) {
	if err := validateFirstConnector(r); err != nil {
		return nil, err
	}
	roles, err := json.Marshal(r.Roles)
	if err != nil {
		return nil, fmt.Errorf("marshal roles: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('api_keys/' || $1 || '/connector', 0))`, r.Tenant); err != nil {
		return nil, fmt.Errorf("lock the connector keys: %w", err)
	}
	// Each connector key the account has or had, but those that ended as another was made. Held: a key's first use, or its
	// person taking it away, waits for what's decided here, or is seen by it.
	rows, err := tx.Query(ctx, `SELECT id, label = $3 AND last_used_at IS NULL AND revoked_at IS NULL, created_at FROM cloud_meta.api_keys
		WHERE tenant_id = $1 AND roles ? $2 AND NOT (label = $4 AND last_used_at IS NULL AND revoked_at IS NOT NULL) FOR UPDATE`,
		r.Tenant, RoleConnector, PlanqueKeyLabel, PlanqueKeyLostLabel)
	if err != nil {
		return nil, fmt.Errorf("read the connector keys: %w", err)
	}
	var lost []string
	var before, justMade bool
	var id string
	var nobodys bool
	var made time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &nobodys, &made}, func() error {
		switch {
		case !nobodys:
			before = true
		case !made.Before(onItsWay):
			justMade = true
		default:
			lost = append(lost, id)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("read the connector keys: %w", err)
	}
	if before {
		return nil, ErrConnectorBefore
	}
	if justMade {
		return nil, ErrConnectorJustMade
	}
	if _, err := tx.Exec(ctx, `UPDATE cloud_meta.api_keys SET label = $2, revoked_at = $3 WHERE id = ANY($1)`, lost, PlanqueKeyLostLabel, r.CreatedAt); err != nil {
		return nil, fmt.Errorf("end a connector key nobody got: %w", err)
	}
	if _, err := tx.Exec(ctx, sqlInsertAPIKey,
		r.ID, r.Tenant, r.Subject, r.Label, roles, r.DomainID, r.AgentID, r.Environment, r.HexHash(), r.CreatedAt, r.ExpiresAt); err != nil {
		return nil, fmt.Errorf("insert api key: %w", err)
	}
	return lost, tx.Commit(ctx)
}
