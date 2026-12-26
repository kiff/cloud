package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// DeveloperSession is one issued developer session. It is a stored row so revocation is per-device: a
// leaked laptop's session can be killed by deleting its row without
// disturbing the subject's other machines. A stateless signed token
// was the alternative, but a developer session can mint runtime keys
// and drive the operator CLI, so its blast radius warrants per-device
// revoke over all-or-nothing.
//
// Only TokenHash is stored; the plaintext token is delivered once
// through the device-token poll and never persisted. Tenant is bound
// at approval and carried here (not embedded in the token).
type DeveloperSession struct {
	ID         string
	Subject    string
	Tenant     string
	Label      string // device label, e.g. the CLI host, for the user to recognize
	TokenHash  [32]byte
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt *time.Time
	RevokedAt  *time.Time
	// RenewedAt is when a voice session's call last renewed it
	// (RenewVoiceSession); nil for one never renewed and every other session.
	RenewedAt *time.Time
	// DevicePublicKey is the phone's P-256 key (SPKI DER), bound when the
	// device flow that minted this session was approved. An answer
	// to a held call through this session counts only with its signature.
	// Nil for a session without one, such as the CLI's.
	DevicePublicKey []byte
	// DeviceID names the approval device the session signed in from,
	// whose key it is. "" for a session without a device key, and
	// for one from before approval devices until LinkLegacyDevices gives it one.
	DeviceID string
	// ApprovalPublicKey is the phone's approval key (P-256, SPKI DER;
	// kiff/tafs#233), whose own access control requires Face ID or the
	// passcode. Once set, what grants authority through the session
	// counts only with its signature. Set once; nil until then.
	ApprovalPublicKey []byte
	// ApprovalMode is how what grants authority through the session is
	// approved (the desktop client contract, §1.1): ApprovalModeKey, with its
	// approval key; ApprovalModeView, never; "" for a session from before
	// approval modes, which approves as it always has; ApprovalModePhone, never
	// here, its approving phone (ApprovesThrough) deciding its asks.
	ApprovalMode string
	// ApprovesThrough is the device id of the phone whose approval paired
	// this computer, for ApprovalModePhone; "" otherwise. The computer's
	// asks go to that phone only, and end when it's removed.
	ApprovesThrough string
	// Purpose is SessionPurposeVoice for a voice call's session, and ""
	// for every other session.
	Purpose string
	// TafID is the taf a voice session was asked for, and AgentID that
	// taf's agent at KIFF, the only agent it may ask a run grant for or read
	// the halt of; both "" otherwise.
	TafID   string
	AgentID string
	// ParentID is the session a voice session was asked for on: it ends
	// when its parent does. "" for a session with no parent.
	ParentID string
}

// A session's approval modes (DeveloperSession.ApprovalMode).
const (
	// ApprovalModeKey: what grants authority counts only with the session's
	// approval key.
	ApprovalModeKey = "key"
	// ApprovalModeView: the session approves nothing, whatever it signs. It
	// reads, refuses, answers hand-offs and signs out.
	ApprovalModeView = "view"
	// ApprovalModePasskey: the session has no approval key; what grants
	// authority counts only with its device's own passkey's assertion
	// (PasskeyAssertionHeader), never its device key (the desktop client
	// contract, §2.6).
	ApprovalModePasskey = "passkey"
	// ApprovalModePhone: a computer whose device key is in software, paired
	// by a phone's approval (design/add-this-mac.md). It approves nothing
	// itself (ViewOnly), holds no approval key, and asks that phone
	// (ApprovesThrough), which approves each ask with its own key.
	ApprovalModePhone = "phone"
)

// KeyStoreSoftware is a device whose device key isn't in hardware
// (ApprovalDevice.KeyStore): code running as the person could use it, so
// nothing it signs approves.
const KeyStoreSoftware = "software"

// IsRevoked reports whether the session has been revoked.
func (s DeveloperSession) IsRevoked() bool { return s.RevokedAt != nil }

// IsExpired reports whether the session's TTL has elapsed by now.
func (s DeveloperSession) IsExpired(now time.Time) bool {
	return !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)
}

// HexHash returns the token hash in lowercase hex (storage/log form).
func (s DeveloperSession) HexHash() string { return hex.EncodeToString(s.TokenHash[:]) }

// Errors surfaced by DeveloperSessionStore implementations.
var (
	ErrDevSessionNotFound  = errors.New("auth: developer session not found")
	ErrDevSessionDuplicate = errors.New("auth: developer session already exists")
	ErrDevSessionRevoked   = errors.New("auth: developer session has been revoked")
	ErrDevSessionExpired   = errors.New("auth: developer session has expired")
	// ErrApprovalKeySet is a second approval key for a session that has
	// one: replacing it means signing in again (kiff/tafs#233).
	ErrApprovalKeySet = errors.New("auth: this session already has an approval key")
	// ErrApprovesThroughPhone is an approval key for a session that approves
	// through its phone (ApprovalModePhone): it never holds one.
	ErrApprovesThroughPhone = errors.New("auth: this session approves through its phone and holds no approval key")
	// ErrVoiceSessionOpen is a voice session asked for while the person
	// has a live one from another session (one call at a time).
	ErrVoiceSessionOpen = errors.New("auth: a voice call is already open")
)

// DeveloperSessionStore is the persistence boundary for developer
// sessions. The middleware uses GetByHash + Touch on every
// developer-session request; `kiff auth logout` uses RevokeByHash;
// `kiff auth status` uses ListActiveForSubject; tenant soft-delete
// uses RevokeAllForTenant (mirroring the API-key store).
type DeveloperSessionStore interface {
	// Insert persists a fresh session. ErrDevSessionDuplicate on an
	// id or hash collision.
	Insert(ctx context.Context, s DeveloperSession) error

	// GetByHash looks up a session by token hash. Returns
	// ErrDevSessionNotFound when absent, ErrDevSessionRevoked when
	// revoked, ErrDevSessionExpired when past its TTL. The `now` is
	// supplied so the store does not couple to a clock.
	GetByHash(ctx context.Context, hash [32]byte, now time.Time) (DeveloperSession, error)

	// Touch records the most recent use. Best-effort for callers.
	Touch(ctx context.Context, id string, at time.Time) error

	// Revoke soft-deletes one session by id (per-device logout).
	// Idempotent; ErrDevSessionNotFound when the id is unknown.
	Revoke(ctx context.Context, id string, at time.Time) error

	// RevokeByHash soft-deletes the session presenting this token
	// (the shape `kiff auth logout` uses — it holds the token, not
	// the id). Idempotent; ErrDevSessionNotFound when unknown.
	RevokeByHash(ctx context.Context, hash [32]byte, at time.Time) error

	// ListActiveForSubject returns the subject's non-revoked,
	// non-expired sessions, newest first.
	ListActiveForSubject(ctx context.Context, subject string, now time.Time) ([]DeveloperSession, error)

	// DeviceSignedOut reports whether device's newest session was ended
	// before its time, by its person or for them. False for one that ran
	// out, and with none kept.
	DeviceSignedOut(ctx context.Context, device string) (bool, error)

	// RevokeAllForSubject revokes every active session for a subject —
	// the "log out everywhere" shape (`kiff auth logout --all`).
	// Idempotent. Returns the number of sessions revoked.
	RevokeAllForSubject(ctx context.Context, subject string, at time.Time) (int, error)

	// RevokeAllForTenant revokes every active session for a tenant
	// (tenant soft-delete). Idempotent.
	RevokeAllForTenant(ctx context.Context, tenant string, at time.Time) error

	// GetByID looks up a session by id, with the same errors as GetByHash.
	// A voice session's check reads its parent with it on every use.
	GetByID(ctx context.Context, id string, now time.Time) (DeveloperSession, error)

	// InsertVoiceSession persists a voice session, one call at a time, in
	// one step: it first ends the person's voice sessions that can't be
	// live any more (past their expiry, asked on a session that has ended)
	// and the one asked on the same session (a call started again from the
	// same device replaces it), then inserts. ErrVoiceSessionOpen when
	// another of the person's sessions holds a live one.
	InsertVoiceSession(ctx context.Context, sess DeveloperSession, now time.Time) error

	// RevokeForDevice revokes every active session a device signed in, as
	// removing the device does: a revoked device leaves no session that
	// still reads as live. Idempotent.
	RevokeForDevice(ctx context.Context, deviceID string, at time.Time) error

	// SetApprovalKey gives a session its approval key, once
	// (kiff/tafs#233). A session that has one is ErrApprovalKeySet,
	// with the session as stored; an unknown, revoked or expired one is
	// ErrDevSessionNotFound.
	SetApprovalKey(ctx context.Context, id string, key []byte, now time.Time) (DeveloperSession, error)

	// ReplaceApprovalKey swaps a session's approval key for a new one, as
	// a re-link the person approved in their browser does (kiff/tafs#233,
	// case 2): the old key signs nothing from then on. It returns the old
	// key (empty when there was none); an unknown, revoked or expired
	// session is ErrDevSessionNotFound.
	ReplaceApprovalKey(ctx context.Context, id string, key []byte, now time.Time) ([]byte, error)
	// LastApprovalKey returns the approval key of the device's newest
	// session that held one, revoked or not: what the device approved with
	// last. Nil when none of its sessions held one.
	LastApprovalKey(ctx context.Context, deviceID string) ([]byte, error)
}

// MemoryDeveloperSessionStore is the in-memory implementation for
// tests and dev. Concurrent-safe.
type MemoryDeveloperSessionStore struct {
	mu     sync.RWMutex
	byID   map[string]DeveloperSession
	byHash map[[32]byte]string
	// endTold is when each session's end was last told (SessionEnds).
	endTold map[string]time.Time
}

// NewMemoryDeveloperSessionStore returns an empty store.
func NewMemoryDeveloperSessionStore() *MemoryDeveloperSessionStore {
	return &MemoryDeveloperSessionStore{
		byID:   make(map[string]DeveloperSession),
		byHash: make(map[[32]byte]string),
	}
}

func (s *MemoryDeveloperSessionStore) Insert(_ context.Context, sess DeveloperSession) error {
	if strings.TrimSpace(sess.ID) == "" {
		return errors.New("auth: developer session id required")
	}
	if strings.TrimSpace(sess.Subject) == "" || strings.TrimSpace(sess.Tenant) == "" {
		return errors.New("auth: developer session subject and tenant required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.byID[sess.ID]; dup {
		return fmt.Errorf("%w: id %q", ErrDevSessionDuplicate, sess.ID)
	}
	if _, dup := s.byHash[sess.TokenHash]; dup {
		return fmt.Errorf("%w: hash collision", ErrDevSessionDuplicate)
	}
	sess.DevicePublicKey = append([]byte(nil), sess.DevicePublicKey...)
	if len(sess.DevicePublicKey) == 0 {
		sess.DevicePublicKey = nil
	}
	sess.ApprovalPublicKey = append([]byte(nil), sess.ApprovalPublicKey...)
	if len(sess.ApprovalPublicKey) == 0 {
		sess.ApprovalPublicKey = nil
	}
	s.byID[sess.ID] = sess
	s.byHash[sess.TokenHash] = sess.ID
	return nil
}

func (s *MemoryDeveloperSessionStore) GetByHash(_ context.Context, hash [32]byte, now time.Time) (DeveloperSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.byHash[hash]
	if !ok {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	sess := s.byID[id]
	if sess.IsRevoked() {
		return sess, ErrDevSessionRevoked
	}
	if sess.IsExpired(now) {
		return sess, ErrDevSessionExpired
	}
	return sess, nil
}

func (s *MemoryDeveloperSessionStore) GetByID(_ context.Context, id string, now time.Time) (DeveloperSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.byID[id]
	if !ok {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	if sess.IsRevoked() {
		return sess, ErrDevSessionRevoked
	}
	if sess.IsExpired(now) {
		return sess, ErrDevSessionExpired
	}
	return sess, nil
}

func (s *MemoryDeveloperSessionStore) InsertVoiceSession(ctx context.Context, sess DeveloperSession, now time.Time) error {
	if sess.Purpose != SessionPurposeVoice || sess.ParentID == "" {
		return errors.New("auth: a voice session needs its purpose and parent")
	}
	s.mu.Lock()
	for id, v := range s.byID {
		if v.Purpose != SessionPurposeVoice || v.Tenant != sess.Tenant || v.Subject != sess.Subject || v.RevokedAt != nil {
			continue
		}
		parent, ok := s.byID[v.ParentID]
		if v.IsExpired(now) || v.ParentID == sess.ParentID || !ok || parent.IsRevoked() || parent.IsExpired(now) {
			t := now.UTC()
			v.RevokedAt = &t
			s.byID[id] = v
			continue
		}
		s.mu.Unlock()
		return ErrVoiceSessionOpen
	}
	s.mu.Unlock()
	return s.Insert(ctx, sess)
}

// revokeChildren revokes the live sessions asked for on parent (its voice
// sessions). The caller holds the lock.
func (s *MemoryDeveloperSessionStore) revokeChildren(parent string, at time.Time) {
	for id, sess := range s.byID {
		if sess.ParentID == parent && sess.RevokedAt == nil {
			t := at
			sess.RevokedAt = &t
			s.byID[id] = sess
		}
	}
}

// RenewVoiceSession renews the voice session id at now, as a long call's
// relay asks through its hold: it lives VoiceSessionTTL from now, never past
// its parent's expiry or until, what the call has paid for. Only a voice
// session not revoked or expired, whose parent is live, is renewed, and only
// before until; else ErrDevSessionNotFound.
func (s *MemoryDeveloperSessionStore) RenewVoiceSession(_ context.Context, id string, now, until time.Time) (DeveloperSession, error) {
	if !until.After(now) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok || sess.Purpose != SessionPurposeVoice || sess.IsRevoked() || sess.IsExpired(now) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	parent, ok := s.byID[sess.ParentID]
	if !ok || parent.IsRevoked() || parent.IsExpired(now) {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	at := now.UTC()
	sess.ExpiresAt = at.Add(VoiceSessionTTL)
	for _, end := range []time.Time{parent.ExpiresAt, until.UTC()} {
		if end.Before(sess.ExpiresAt) {
			sess.ExpiresAt = end
		}
	}
	sess.RenewedAt = &at
	s.byID[id] = sess
	return sess, nil
}

func (s *MemoryDeveloperSessionStore) Touch(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok {
		return ErrDevSessionNotFound
	}
	at = at.UTC()
	sess.LastSeenAt = &at
	s.byID[id] = sess
	return nil
}

func (s *MemoryDeveloperSessionStore) Revoke(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok {
		return ErrDevSessionNotFound
	}
	at = at.UTC()
	s.revokeChildren(id, at)
	if sess.RevokedAt != nil {
		return nil
	}
	sess.RevokedAt = &at
	s.byID[id] = sess
	return nil
}

func (s *MemoryDeveloperSessionStore) RevokeByHash(_ context.Context, hash [32]byte, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byHash[hash]
	if !ok {
		return ErrDevSessionNotFound
	}
	sess := s.byID[id]
	at = at.UTC()
	s.revokeChildren(id, at)
	if sess.RevokedAt != nil {
		return nil
	}
	sess.RevokedAt = &at
	s.byID[id] = sess
	return nil
}

func (s *MemoryDeveloperSessionStore) ListActiveForSubject(_ context.Context, subject string, now time.Time) ([]DeveloperSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]DeveloperSession, 0)
	for _, sess := range s.byID {
		if sess.Subject != subject || sess.IsRevoked() || sess.IsExpired(now) {
			continue
		}
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryDeveloperSessionStore) RevokeAllForSubject(_ context.Context, subject string, at time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at = at.UTC()
	n := 0
	for id, sess := range s.byID {
		if sess.Subject == subject && sess.RevokedAt == nil {
			sess.RevokedAt = &at
			s.byID[id] = sess
			n++
		}
	}
	return n, nil
}

func (s *MemoryDeveloperSessionStore) RevokeAllForTenant(_ context.Context, tenant string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at = at.UTC()
	for id, sess := range s.byID {
		if sess.Tenant == tenant && sess.RevokedAt == nil {
			sess.RevokedAt = &at
			s.byID[id] = sess
		}
	}
	return nil
}

func (s *MemoryDeveloperSessionStore) ReplaceApprovalKey(_ context.Context, id string, key []byte, now time.Time) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok || sess.IsRevoked() || sess.IsExpired(now) || sess.Purpose == SessionPurposeVoice {
		return nil, ErrDevSessionNotFound
	}
	if sess.ApprovalMode == ApprovalModePhone {
		return nil, ErrApprovesThroughPhone
	}
	old := sess.ApprovalPublicKey
	sess.ApprovalPublicKey = append([]byte(nil), key...)
	s.byID[id] = sess
	return old, nil
}

func (s *MemoryDeveloperSessionStore) SetApprovalKey(_ context.Context, id string, key []byte, now time.Time) (DeveloperSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	if !ok || sess.IsRevoked() || sess.IsExpired(now) || sess.Purpose == SessionPurposeVoice {
		return DeveloperSession{}, ErrDevSessionNotFound
	}
	if sess.ApprovalMode == ApprovalModePhone {
		return sess, ErrApprovesThroughPhone
	}
	if len(sess.ApprovalPublicKey) > 0 {
		return sess, ErrApprovalKeySet
	}
	sess.ApprovalPublicKey = append([]byte(nil), key...)
	if sess.ApprovalMode == ApprovalModeView {
		sess.ApprovalMode = ApprovalModeKey
	}
	s.byID[id] = sess
	return sess, nil
}

// TenantOf returns the account a session is on, revoked or not.
// ErrDevSessionNotFound when the id is unknown. (TestTenantGuard reads it
// before a session's approval key changes.)
func (s *MemoryDeveloperSessionStore) TenantOf(_ context.Context, id string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.byID[id]
	if !ok {
		return "", ErrDevSessionNotFound
	}
	return sess.Tenant, nil
}

// SessionApprovalKey is a live session's approval key, with the device that
// signed the session in ("" for a session with no device).
type SessionApprovalKey struct {
	DeviceID string
	Key      []byte
}

// ApprovalKeysInTenant returns the approval keys of an account's sessions
// that aren't revoked or expired, each with its device: what the proofs'
// check reads beside the devices and passkeys (a test tenant may hold only
// proof test keys). Whether the device is live is the check's to say, as
// the middleware's: a session of a revoked device signs nothing.
func (s *MemoryDeveloperSessionStore) ApprovalKeysInTenant(_ context.Context, tenant string, now time.Time) ([]SessionApprovalKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var keys []SessionApprovalKey
	for _, sess := range s.byID {
		if sess.Tenant == tenant && len(sess.ApprovalPublicKey) > 0 && !sess.IsRevoked() && !sess.IsExpired(now) {
			keys = append(keys, SessionApprovalKey{DeviceID: sess.DeviceID, Key: append([]byte(nil), sess.ApprovalPublicKey...)})
		}
	}
	return keys, nil
}

func (s *MemoryDeveloperSessionStore) LastApprovalKey(_ context.Context, deviceID string) ([]byte, error) {
	if deviceID == "" {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var last *DeveloperSession
	for _, sess := range s.byID {
		if sess.DeviceID != deviceID || len(sess.ApprovalPublicKey) == 0 {
			continue
		}
		if last == nil || sess.CreatedAt.After(last.CreatedAt) || (sess.CreatedAt.Equal(last.CreatedAt) && sess.ID > last.ID) {
			sess := sess
			last = &sess
		}
	}
	if last == nil {
		return nil, nil
	}
	return append([]byte(nil), last.ApprovalPublicKey...), nil
}

func (s *MemoryDeveloperSessionStore) RevokeForDevice(_ context.Context, deviceID string, at time.Time) error {
	if deviceID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.byID {
		if sess.DeviceID == deviceID && !sess.IsRevoked() {
			t := at
			sess.RevokedAt = &t
			s.byID[id] = sess
		}
	}
	return nil
}

// DeviceSignedOut implements DeveloperSessionStore.
func (s *MemoryDeveloperSessionStore) DeviceSignedOut(_ context.Context, device string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var last DeveloperSession
	for _, sess := range s.byID {
		if sess.DeviceID == device && sess.Purpose == "" && (last.ID == "" || sess.CreatedAt.After(last.CreatedAt)) {
			last = sess
		}
	}
	return last.RevokedAt != nil && last.RevokedAt.Before(last.ExpiresAt), nil
}
