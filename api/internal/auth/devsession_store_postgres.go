package auth

import (
	"context"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/onetx"
	"github.com/kiff/cloud/api/internal/pgschema"
)

//go:embed sql/developer_sessions.sql
var developerSessionsSQL string

// DeveloperSessionsSchemaSQL returns the DDL that creates
// cloud_meta.developer_sessions. Idempotent.
func DeveloperSessionsSchemaSQL() string { return developerSessionsSQL }

// ApplyDeveloperSessionsSchema runs the developer_sessions DDL against
// pool. Idempotent. Call once at API startup, after ApplyCloudMeta
// (the foreign key requires cloud_meta.tenants).
func ApplyDeveloperSessionsSchema(ctx context.Context, pool *pgxpool.Pool) error {
	if err := pgschema.Apply(ctx, pool, "auth/developer_sessions", developerSessionsSQL); err != nil {
		return fmt.Errorf("apply developer_sessions schema: %w", err)
	}
	return nil
}

// PostgresDeveloperSessionStore persists developer sessions in
// cloud_meta.developer_sessions. Queries are schema-qualified so the
// pool's search_path need not point at cloud_meta.
type PostgresDeveloperSessionStore struct {
	pool *pgxpool.Pool
}

// NewPostgresDeveloperSessionStore wraps pool. The caller owns the
// pool's lifetime and must have run ApplyDeveloperSessionsSchema.
func NewPostgresDeveloperSessionStore(pool *pgxpool.Pool) *PostgresDeveloperSessionStore {
	return &PostgresDeveloperSessionStore{pool: pool}
}

const sqlInsertDevSession = `
INSERT INTO cloud_meta.developer_sessions (id, tenant_id, subject, label, token_hash, created_at, expires_at, device_public_key, device_id, approval_public_key, approval_mode, purpose, taf_id, agent_id, parent_id, approves_through)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, $11, $12, NULLIF($13, ''), NULLIF($14, ''), NULLIF($15, ''), NULLIF($16, ''))
`

const sqlSelectDevSessionByHash = `
SELECT id, tenant_id, subject, label, token_hash, created_at, expires_at, last_seen_at, revoked_at, device_public_key, COALESCE(device_id, ''), approval_public_key, approval_mode, purpose, COALESCE(taf_id, ''), COALESCE(agent_id, ''), COALESCE(parent_id, ''), renewed_at, COALESCE(approves_through, '')
FROM cloud_meta.developer_sessions
WHERE token_hash = $1
`

const sqlTouchDevSession = `
UPDATE cloud_meta.developer_sessions SET last_seen_at = $2 WHERE id = $1
`

// A session's revoke ends the sessions asked for on it (its voice sessions)
// in the same statement.
const sqlRevokeDevSession = `
UPDATE cloud_meta.developer_sessions SET revoked_at = $2 WHERE (id = $1 OR parent_id = $1) AND revoked_at IS NULL
`

const sqlRevokeDevSessionByHash = `
UPDATE cloud_meta.developer_sessions SET revoked_at = $2
WHERE (token_hash = $1 OR parent_id = (SELECT id FROM cloud_meta.developer_sessions WHERE token_hash = $1)) AND revoked_at IS NULL
`

// sqlEndStaleVoiceSessions ends the person's voice sessions that can't be
// live any more, and the one asked on the same session ($3), before a new
// one is inserted.
const sqlEndStaleVoiceSessions = `
UPDATE cloud_meta.developer_sessions v SET revoked_at = $4
WHERE v.tenant_id = $1 AND v.subject = $2 AND v.purpose = 'voice' AND v.revoked_at IS NULL
  AND (v.expires_at <= $4 OR v.parent_id = $3 OR NOT EXISTS (
    SELECT 1 FROM cloud_meta.developer_sessions p
    WHERE p.id = v.parent_id AND p.revoked_at IS NULL AND p.expires_at > $4))
`

const sqlListActiveDevSessions = `
SELECT id, tenant_id, subject, label, token_hash, created_at, expires_at, last_seen_at, revoked_at, device_public_key, COALESCE(device_id, ''), approval_public_key, approval_mode, purpose, COALESCE(taf_id, ''), COALESCE(agent_id, ''), COALESCE(parent_id, ''), renewed_at, COALESCE(approves_through, '')
FROM cloud_meta.developer_sessions
WHERE subject = $1 AND revoked_at IS NULL AND expires_at > $2
ORDER BY created_at DESC
`

// sqlSetApprovalKey sets the key only where none is: a session gets
// one approval key, and replacing it means signing in again. A view-only
// session that may take its first key is held to it from then on ('key');
// a session from before approval modes keeps its mode.
const sqlSetApprovalKey = `
UPDATE cloud_meta.developer_sessions SET approval_public_key = $2,
    approval_mode = CASE WHEN approval_mode = 'view' THEN 'key' ELSE approval_mode END
WHERE id = $1 AND approval_public_key IS NULL AND revoked_at IS NULL AND expires_at > $3 AND purpose = ''
  AND approval_mode <> 'phone'
`

// sqlReplaceApprovalKey swaps the key and returns the old one, read under
// the row's lock in the same statement.
const sqlReplaceApprovalKey = `
UPDATE cloud_meta.developer_sessions s SET approval_public_key = $2
FROM (SELECT id, approval_public_key AS old FROM cloud_meta.developer_sessions WHERE id = $1 FOR UPDATE) o
WHERE s.id = o.id AND s.revoked_at IS NULL AND s.expires_at > $3 AND s.purpose = '' AND s.approval_mode <> 'phone'
RETURNING o.old
`

// sqlRenewVoiceSession renews a live voice session whose parent is live:
// VoiceSessionTTL ($3) from now ($2), never past the parent's expiry or $4.
const sqlRenewVoiceSession = `
UPDATE cloud_meta.developer_sessions v SET expires_at = LEAST($2::timestamptz + make_interval(secs => $3::double precision), p.expires_at, $4::timestamptz), renewed_at = $2
FROM cloud_meta.developer_sessions p
WHERE v.id = $1 AND v.purpose = 'voice' AND v.revoked_at IS NULL AND v.expires_at > $2
  AND p.id = v.parent_id AND p.revoked_at IS NULL AND p.expires_at > $2
RETURNING v.id
`

const sqlSelectDevSessionByID = `
SELECT id, tenant_id, subject, label, token_hash, created_at, expires_at, last_seen_at, revoked_at, device_public_key, COALESCE(device_id, ''), approval_public_key, approval_mode, purpose, COALESCE(taf_id, ''), COALESCE(agent_id, ''), COALESCE(parent_id, ''), renewed_at, COALESCE(approves_through, '')
FROM cloud_meta.developer_sessions
WHERE id = $1
`

const sqlRevokeAllDevSessionsForTenant = `
UPDATE cloud_meta.developer_sessions SET revoked_at = $2 WHERE tenant_id = $1 AND revoked_at IS NULL
`

const sqlRevokeAllDevSessionsForSubject = `
UPDATE cloud_meta.developer_sessions SET revoked_at = $2 WHERE subject = $1 AND revoked_at IS NULL
`

func (s *PostgresDeveloperSessionStore) Insert(ctx context.Context, sess DeveloperSession) error {
	if strings.TrimSpace(sess.ID) == "" {
		return errors.New("auth: developer session id required")
	}
	if strings.TrimSpace(sess.Subject) == "" || strings.TrimSpace(sess.Tenant) == "" {
		return errors.New("auth: developer session subject and tenant required")
	}
	if sess.ExpiresAt.IsZero() {
		return errors.New("auth: developer session expires_at required")
	}
	_, err := s.pool.Exec(ctx, sqlInsertDevSession,
		sess.ID, sess.Tenant, sess.Subject, sess.Label, hex.EncodeToString(sess.TokenHash[:]), sess.CreatedAt.UTC(), sess.ExpiresAt.UTC(),
		deviceKeyColumn(sess.DevicePublicKey), sess.DeviceID, deviceKeyColumn(sess.ApprovalPublicKey), sess.ApprovalMode,
		sess.Purpose, sess.TafID, sess.AgentID, sess.ParentID, sess.ApprovesThrough,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
			return fmt.Errorf("%w: id=%q", ErrDevSessionDuplicate, sess.ID)
		}
		return fmt.Errorf("insert developer session: %w", err)
	}
	return nil
}

func (s *PostgresDeveloperSessionStore) GetByHash(ctx context.Context, hash [32]byte, now time.Time) (DeveloperSession, error) {
	row := s.pool.QueryRow(ctx, sqlSelectDevSessionByHash, hex.EncodeToString(hash[:]))
	sess, err := scanDevSession(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeveloperSession{}, ErrDevSessionNotFound
		}
		return DeveloperSession{}, err
	}
	if sess.IsRevoked() {
		return sess, ErrDevSessionRevoked
	}
	if sess.IsExpired(now) {
		return sess, ErrDevSessionExpired
	}
	return sess, nil
}

func (s *PostgresDeveloperSessionStore) GetByID(ctx context.Context, id string, now time.Time) (DeveloperSession, error) {
	sess, err := scanDevSession(s.pool.QueryRow(ctx, sqlSelectDevSessionByID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeveloperSession{}, ErrDevSessionNotFound
		}
		return DeveloperSession{}, err
	}
	if sess.IsRevoked() {
		return sess, ErrDevSessionRevoked
	}
	if sess.IsExpired(now) {
		return sess, ErrDevSessionExpired
	}
	return sess, nil
}

func (s *PostgresDeveloperSessionStore) InsertVoiceSession(ctx context.Context, sess DeveloperSession, now time.Time) error {
	return s.InsertVoiceSessionWithin(ctx, sess, now, nil)
}

// InsertVoiceSessionWithin is InsertVoiceSession, with within run in the
// same transaction once the session is inserted: the call's hold. An error
// from within inserts nothing, and is returned as it is.
func (s *PostgresDeveloperSessionStore) InsertVoiceSessionWithin(ctx context.Context, sess DeveloperSession, now time.Time, within func(context.Context, pgx.Tx) error) error {
	if sess.Purpose != SessionPurposeVoice || sess.ParentID == "" {
		return errors.New("auth: a voice session needs its purpose and parent")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin voice session: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, sqlEndStaleVoiceSessions, sess.Tenant, sess.Subject, sess.ParentID, now.UTC()); err != nil {
		return fmt.Errorf("end stale voice sessions: %w", err)
	}
	_, err = tx.Exec(ctx, sqlInsertDevSession,
		sess.ID, sess.Tenant, sess.Subject, sess.Label, hex.EncodeToString(sess.TokenHash[:]), sess.CreatedAt.UTC(), sess.ExpiresAt.UTC(),
		deviceKeyColumn(sess.DevicePublicKey), sess.DeviceID, deviceKeyColumn(sess.ApprovalPublicKey), sess.ApprovalMode,
		sess.Purpose, sess.TafID, sess.AgentID, sess.ParentID, sess.ApprovesThrough,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "developer_sessions_voice_open_key" {
			return ErrVoiceSessionOpen
		}
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: id=%q", ErrDevSessionDuplicate, sess.ID)
		}
		return fmt.Errorf("insert voice session: %w", err)
	}
	if within != nil {
		if err := within(onetx.With(ctx, s.pool, tx), tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "developer_sessions_voice_open_key" {
			return ErrVoiceSessionOpen
		}
		return fmt.Errorf("commit voice session: %w", err)
	}
	return nil
}

func (s *PostgresDeveloperSessionStore) Touch(ctx context.Context, id string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, sqlTouchDevSession, id, at.UTC())
	if err != nil {
		return fmt.Errorf("touch developer session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrDevSessionNotFound
	}
	return nil
}

func (s *PostgresDeveloperSessionStore) Revoke(ctx context.Context, id string, at time.Time) error {
	tag, err := s.pool.Exec(ctx, sqlRevokeDevSession, id, at.UTC())
	if err != nil {
		return fmt.Errorf("revoke developer session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM cloud_meta.developer_sessions WHERE id = $1)", id).Scan(&exists); err != nil {
			return fmt.Errorf("check developer session existence: %w", err)
		}
		if !exists {
			return ErrDevSessionNotFound
		}
		// Already revoked — idempotent.
	}
	return nil
}

func (s *PostgresDeveloperSessionStore) RevokeByHash(ctx context.Context, hash [32]byte, at time.Time) error {
	tag, err := s.pool.Exec(ctx, sqlRevokeDevSessionByHash, hex.EncodeToString(hash[:]), at.UTC())
	if err != nil {
		return fmt.Errorf("revoke developer session by hash: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM cloud_meta.developer_sessions WHERE token_hash = $1)", hex.EncodeToString(hash[:])).Scan(&exists); err != nil {
			return fmt.Errorf("check developer session existence: %w", err)
		}
		if !exists {
			return ErrDevSessionNotFound
		}
		// Already revoked — idempotent.
	}
	return nil
}

func (s *PostgresDeveloperSessionStore) ListActiveForSubject(ctx context.Context, subject string, now time.Time) ([]DeveloperSession, error) {
	rows, err := s.pool.Query(ctx, sqlListActiveDevSessions, subject, now.UTC())
	if err != nil {
		return nil, fmt.Errorf("list developer sessions: %w", err)
	}
	defer rows.Close()
	out := make([]DeveloperSession, 0)
	for rows.Next() {
		sess, err := scanDevSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// RenewVoiceSession renews the voice session id at now, as a long call's
// relay asks through its hold: it lives VoiceSessionTTL from now, never past
// its parent's expiry or until, what the call has paid for. Only a voice
// session not revoked or expired, whose parent is live, is renewed, and only
// before until; else ErrDevSessionNotFound.
func (s *PostgresDeveloperSessionStore) RenewVoiceSession(ctx context.Context, id string, now, until time.Time) (DeveloperSession, error) {
	if !until.After(now) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	var got string
	err := s.pool.QueryRow(ctx, sqlRenewVoiceSession, id, now.UTC(), VoiceSessionTTL.Seconds(), until.UTC()).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	if err != nil {
		return DeveloperSession{}, fmt.Errorf("renew voice session: %w", err)
	}
	return scanDevSession(s.pool.QueryRow(ctx, sqlSelectDevSessionByID, id))
}

func (s *PostgresDeveloperSessionStore) RevokeAllForSubject(ctx context.Context, subject string, at time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, sqlRevokeAllDevSessionsForSubject, subject, at.UTC())
	if err != nil {
		return 0, fmt.Errorf("revoke all developer sessions for subject: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func (s *PostgresDeveloperSessionStore) RevokeAllForTenant(ctx context.Context, tenant string, at time.Time) error {
	if _, err := s.pool.Exec(ctx, sqlRevokeAllDevSessionsForTenant, tenant, at.UTC()); err != nil {
		return fmt.Errorf("revoke all developer sessions for tenant: %w", err)
	}
	return nil
}

// devSessionRowScanner is satisfied by both pgx.Row and pgx.Rows.
type devSessionRowScanner interface {
	Scan(dest ...any) error
}

func scanDevSession(row devSessionRowScanner) (DeveloperSession, error) {
	var (
		sess     DeveloperSession
		hashHex  string
		lastSeen *time.Time
		revoked  *time.Time
	)
	if err := row.Scan(&sess.ID, &sess.Tenant, &sess.Subject, &sess.Label, &hashHex, &sess.CreatedAt, &sess.ExpiresAt, &lastSeen, &revoked, &sess.DevicePublicKey, &sess.DeviceID, &sess.ApprovalPublicKey, &sess.ApprovalMode, &sess.Purpose, &sess.TafID, &sess.AgentID, &sess.ParentID, &sess.RenewedAt, &sess.ApprovesThrough); err != nil {
		return DeveloperSession{}, err
	}
	hashBytes, err := hex.DecodeString(strings.TrimSpace(hashHex))
	if err != nil {
		return DeveloperSession{}, fmt.Errorf("decode token_hash: %w", err)
	}
	if len(hashBytes) != 32 {
		return DeveloperSession{}, fmt.Errorf("token_hash length: got %d, want 32", len(hashBytes))
	}
	copy(sess.TokenHash[:], hashBytes)
	sess.LastSeenAt = lastSeen
	sess.RevokedAt = revoked
	return sess, nil
}

// deviceKeyColumn stores a missing key as NULL, not an empty value.
func deviceKeyColumn(k []byte) any {
	if len(k) == 0 {
		return nil
	}
	return k
}

// Compile-time assertion that the Postgres store satisfies the interface.
var _ DeveloperSessionStore = (*PostgresDeveloperSessionStore)(nil)

func (s *PostgresDeveloperSessionStore) ReplaceApprovalKey(ctx context.Context, id string, key []byte, now time.Time) ([]byte, error) {
	var old []byte
	err := s.pool.QueryRow(ctx, sqlReplaceApprovalKey, id, key, now.UTC()).Scan(&old)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDevSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("replace approval key: %w", err)
	}
	return old, nil
}

func (s *PostgresDeveloperSessionStore) SetApprovalKey(ctx context.Context, id string, key []byte, now time.Time) (DeveloperSession, error) {
	tag, err := s.pool.Exec(ctx, sqlSetApprovalKey, id, key, now.UTC())
	if err != nil {
		return DeveloperSession{}, fmt.Errorf("set approval key: %w", err)
	}
	sess, err := scanDevSession(s.pool.QueryRow(ctx, sqlSelectDevSessionByID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	if err != nil {
		return DeveloperSession{}, fmt.Errorf("read developer session: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return sess, nil
	}
	if sess.IsRevoked() || sess.IsExpired(now) || sess.Purpose == SessionPurposeVoice {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	if sess.ApprovalMode == ApprovalModePhone {
		return sess, ErrApprovesThroughPhone
	}
	return sess, ErrApprovalKeySet
}

const sqlSelectDevSessionTenant = `
SELECT tenant_id FROM cloud_meta.developer_sessions WHERE id = $1
`

const sqlSelectApprovalKeysInTenant = `
SELECT COALESCE(device_id, ''), approval_public_key FROM cloud_meta.developer_sessions
WHERE tenant_id = $1 AND approval_public_key IS NOT NULL AND revoked_at IS NULL AND expires_at > $2
`

const sqlRevokeDevSessionsForDevice = `
UPDATE cloud_meta.developer_sessions SET revoked_at = $2 WHERE device_id = $1 AND revoked_at IS NULL
`

// TenantOf returns the account a session is on, revoked or not.
// ErrDevSessionNotFound when the id is unknown.
func (s *PostgresDeveloperSessionStore) TenantOf(ctx context.Context, id string) (string, error) {
	var tenant string
	err := s.pool.QueryRow(ctx, sqlSelectDevSessionTenant, id).Scan(&tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrDevSessionNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read developer session tenant: %w", err)
	}
	return tenant, nil
}

// ApprovalKeysInTenant returns the approval keys of an account's sessions
// that aren't revoked or expired, each with its device.
func (s *PostgresDeveloperSessionStore) ApprovalKeysInTenant(ctx context.Context, tenant string, now time.Time) ([]SessionApprovalKey, error) {
	rows, err := s.pool.Query(ctx, sqlSelectApprovalKeysInTenant, tenant, now.UTC())
	if err != nil {
		return nil, fmt.Errorf("list approval keys: %w", err)
	}
	defer rows.Close()
	var keys []SessionApprovalKey
	for rows.Next() {
		var k SessionApprovalKey
		if err := rows.Scan(&k.DeviceID, &k.Key); err != nil {
			return nil, fmt.Errorf("scan approval key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (s *PostgresDeveloperSessionStore) LastApprovalKey(ctx context.Context, deviceID string) ([]byte, error) {
	if deviceID == "" {
		return nil, nil
	}
	var key []byte
	err := s.pool.QueryRow(ctx, `SELECT approval_public_key FROM cloud_meta.developer_sessions
WHERE device_id = $1 AND approval_public_key IS NOT NULL ORDER BY created_at DESC, id DESC LIMIT 1`, deviceID).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read a device's last approval key: %w", err)
	}
	return key, nil
}

func (s *PostgresDeveloperSessionStore) RevokeForDevice(ctx context.Context, deviceID string, at time.Time) error {
	if deviceID == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, sqlRevokeDevSessionsForDevice, deviceID, at.UTC()); err != nil {
		return fmt.Errorf("revoke a device's sessions: %w", err)
	}
	return nil
}

// DeviceSignedOut implements DeveloperSessionStore.
func (s *PostgresDeveloperSessionStore) DeviceSignedOut(ctx context.Context, device string) (bool, error) {
	var out bool
	err := s.pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL AND revoked_at < expires_at FROM cloud_meta.developer_sessions
		WHERE device_id = $1 AND purpose = '' ORDER BY created_at DESC LIMIT 1`, device).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read how a device's session ended: %w", err)
	}
	return out, nil
}
