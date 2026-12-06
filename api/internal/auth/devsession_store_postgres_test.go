package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

func truncateDevSessions(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), "TRUNCATE cloud_meta.developer_sessions"); err != nil {
		t.Fatalf("truncate developer_sessions: %v", err)
	}
}

func TestPostgresDeveloperSessionStore_Roundtrip(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)

	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	gen, err := auth.NewDevSessionToken()
	if err != nil {
		t.Fatalf("NewDevSessionToken: %v", err)
	}
	sess := auth.DeveloperSession{
		ID: "sess-" + tenantID, Subject: "human-1", Tenant: tenantID, Label: "laptop",
		TokenHash: gen.Hash, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
	}
	if err := store.Insert(ctx, sess); err != nil {
		t.Fatalf("insert: %v", err)
	}

	// Active lookup. A session without a device key reads back without one.
	got, err := store.GetByHash(ctx, gen.Hash, now)
	if err != nil || got.ID != sess.ID || got.Tenant != tenantID || got.Subject != "human-1" || got.DevicePublicKey != nil {
		t.Fatalf("get active: %v (%+v)", err, got)
	}

	// A phone's session keeps its key, in the lookup and the list.
	phoneGen, _ := auth.NewDevSessionToken()
	key := []byte{0x30, 0x59, 0x01, 0x02, 0x03}
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "phone-" + tenantID, Subject: "human-2", Tenant: tenantID, Label: "tafs on iPhone",
		TokenHash: phoneGen.Hash, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour), DevicePublicKey: key}); err != nil {
		t.Fatalf("insert phone: %v", err)
	}
	if got, err := store.GetByHash(ctx, phoneGen.Hash, now); err != nil || string(got.DevicePublicKey) != string(key) {
		t.Fatalf("phone session key = %x, %v", got.DevicePublicKey, err)
	}
	if list, err := store.ListActiveForSubject(ctx, "human-2", now); err != nil || len(list) != 1 || string(list[0].DevicePublicKey) != string(key) {
		t.Fatalf("phone session in list = %+v, %v", list, err)
	}

	// Touch + list-active.
	if err := store.Touch(ctx, sess.ID, now.Add(time.Minute)); err != nil {
		t.Fatalf("touch: %v", err)
	}
	list, err := store.ListActiveForSubject(ctx, "human-1", now)
	if err != nil || len(list) != 1 {
		t.Fatalf("list active: %v (n=%d)", err, len(list))
	}

	// Expired past TTL.
	if _, err := store.GetByHash(ctx, gen.Hash, now.Add(48*time.Hour)); err != auth.ErrDevSessionExpired {
		t.Errorf("want ErrDevSessionExpired, got %v", err)
	}

	// Per-device revoke via hash (the logout shape).
	if err := store.RevokeByHash(ctx, gen.Hash, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("revoke by hash: %v", err)
	}
	if _, err := store.GetByHash(ctx, gen.Hash, now.Add(3*time.Minute)); err != auth.ErrDevSessionRevoked {
		t.Errorf("want ErrDevSessionRevoked, got %v", err)
	}
	// Revoked drops out of the active list.
	if list, _ := store.ListActiveForSubject(ctx, "human-1", now.Add(3*time.Minute)); len(list) != 0 {
		t.Errorf("revoked session should not be active-listed; got %d", len(list))
	}
	// RevokeByHash is idempotent.
	if err := store.RevokeByHash(ctx, gen.Hash, now.Add(4*time.Minute)); err != nil {
		t.Errorf("second revoke should be idempotent, got %v", err)
	}
}

func TestPostgresDeveloperSessionStore_NotFoundAndDuplicate(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)

	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC()

	gen, _ := auth.NewDevSessionToken()
	if _, err := store.GetByHash(ctx, gen.Hash, now); err != auth.ErrDevSessionNotFound {
		t.Errorf("unknown hash: want ErrDevSessionNotFound, got %v", err)
	}
	sess := auth.DeveloperSession{
		ID: "dup-" + tenantID, Subject: "h", Tenant: tenantID,
		TokenHash: gen.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := store.Insert(ctx, sess); err != nil {
		t.Fatalf("insert: %v", err)
	}
	// Insert wraps ErrDevSessionDuplicate, so errors.Is matches.
	if err := store.Insert(ctx, sess); !errors.Is(err, auth.ErrDevSessionDuplicate) {
		t.Errorf("duplicate insert: want ErrDevSessionDuplicate, got %v", err)
	}
}

// kiff/tafs#233: a session gets one approval key, at sign-in or by its
// first registration; a second is refused with the session as stored,
// and a revoked session takes none.
func TestPostgresDeveloperSessionStore_ApprovalKeyOnce(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	gen, _ := auth.NewDevSessionToken()
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "phone-" + tenantID, Subject: "human-1", Tenant: tenantID,
		TokenHash: gen.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if got, err := store.SetApprovalKey(ctx, "phone-"+tenantID, []byte{2}, now); err != nil || string(got.ApprovalPublicKey) != "\x02" {
		t.Fatalf("first key: %v %+v", err, got)
	}
	if got, err := store.SetApprovalKey(ctx, "phone-"+tenantID, []byte{3}, now); !errors.Is(err, auth.ErrApprovalKeySet) || string(got.ApprovalPublicKey) != "\x02" {
		t.Fatalf("second key: %v %+v", err, got)
	}
	if got, err := store.GetByHash(ctx, gen.Hash, now); err != nil || string(got.ApprovalPublicKey) != "\x02" {
		t.Fatalf("read back: %v %+v", err, got)
	}

	// A session from before approval modes keeps its mode; a view-only one
	// is held to the key it took.
	if got, _ := store.GetByHash(ctx, gen.Hash, now); got.ApprovalMode != "" {
		t.Fatalf("a session from before approval modes changed mode: %q", got.ApprovalMode)
	}
	view, _ := auth.NewDevSessionToken()
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "view-" + tenantID, Subject: "human-1", Tenant: tenantID,
		TokenHash: view.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}, ApprovalMode: auth.ApprovalModeView}); err != nil {
		t.Fatalf("insert view-only: %v", err)
	}
	if got, err := store.SetApprovalKey(ctx, "view-"+tenantID, []byte{6}, now); err != nil || got.ApprovalMode != auth.ApprovalModeKey {
		t.Fatalf("a view-only session's first key: %v %+v", err, got)
	}

	// Given at sign-in, it is the session's one key.
	signedIn, _ := auth.NewDevSessionToken()
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "signin-" + tenantID, Subject: "human-1", Tenant: tenantID,
		TokenHash: signedIn.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}, ApprovalPublicKey: []byte{4}}); err != nil {
		t.Fatalf("insert with key: %v", err)
	}
	if _, err := store.SetApprovalKey(ctx, "signin-"+tenantID, []byte{5}, now); !errors.Is(err, auth.ErrApprovalKeySet) {
		t.Fatalf("a key after sign-in's: %v", err)
	}

	// A revoked or unknown session takes none.
	revoked, _ := auth.NewDevSessionToken()
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "revoked-" + tenantID, Subject: "human-1", Tenant: tenantID,
		TokenHash: revoked.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := store.Revoke(ctx, "revoked-"+tenantID, now); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"revoked-" + tenantID, "nobody"} {
		if _, err := store.SetApprovalKey(ctx, id, []byte{6}, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// A re-link swaps the session's approval key and returns the old one; an
// ended session takes none.
func TestPostgresDeveloperSessionStore_ReplaceApprovalKey(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	gen, _ := auth.NewDevSessionToken()
	if err := store.Insert(ctx, auth.DeveloperSession{ID: "phone-" + tenantID, Subject: "human-1", Tenant: tenantID,
		TokenHash: gen.Hash, CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}, ApprovalPublicKey: []byte{2}}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if old, err := store.ReplaceApprovalKey(ctx, "phone-"+tenantID, []byte{3}, now); err != nil || string(old) != "\x02" {
		t.Fatalf("replace: %v %x", err, old)
	}
	if got, err := store.GetByHash(ctx, gen.Hash, now); err != nil || string(got.ApprovalPublicKey) != "\x03" {
		t.Fatalf("read back: %v %+v", err, got)
	}
	if err := store.Revoke(ctx, "phone-"+tenantID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReplaceApprovalKey(ctx, "phone-"+tenantID, []byte{4}, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Fatalf("a revoked session: %v", err)
	}
	if _, err := store.ReplaceApprovalKey(ctx, "nope-"+tenantID, []byte{4}, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Fatalf("an unknown session: %v", err)
	}
}

// A session says its account (TenantOf), and an account's live sessions say
// their approval keys (ApprovalKeysInTenant): what TestTenantGuard and the
// proofs' check read. Revoked and expired sessions' keys don't count.
func TestPostgresDeveloperSessionStore_TenantAndApprovalKeys(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	add := func(id string, approval []byte, expires time.Time) {
		t.Helper()
		gen, _ := auth.NewDevSessionToken()
		if err := store.Insert(ctx, auth.DeveloperSession{ID: id, Subject: "human-1", Tenant: tenantID, TokenHash: gen.Hash,
			CreatedAt: now, ExpiresAt: expires, DevicePublicKey: []byte{1}, ApprovalPublicKey: approval}); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	add("live-"+tenantID, []byte{2}, now.Add(time.Hour))
	add("none-"+tenantID, nil, now.Add(time.Hour))
	add("expired-"+tenantID, []byte{3}, now.Add(-time.Minute))
	add("revoked-"+tenantID, []byte{4}, now.Add(time.Hour))
	if err := store.Revoke(ctx, "revoked-"+tenantID, now); err != nil {
		t.Fatal(err)
	}

	if got, err := store.TenantOf(ctx, "revoked-"+tenantID); err != nil || got != tenantID {
		t.Fatalf("a session's account: %q %v", got, err)
	}
	if _, err := store.TenantOf(ctx, "nobody"); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Fatalf("an unknown session: %v", err)
	}
	keys, err := store.ApprovalKeysInTenant(ctx, tenantID, now)
	if err != nil || len(keys) != 1 || string(keys[0].Key) != "\x02" {
		t.Fatalf("the live approval keys: %v %v", keys, err)
	}

	// A device's sessions end with it; another device's and a session with no device stay.
	// Sessions name real devices: developer_sessions.device_id is a foreign key.
	if err := auth.ApplyDevicesSchema(ctx, pool); err != nil {
		t.Fatalf("ApplyDevicesSchema: %v", err)
	}
	devices := auth.NewPostgresDeviceStore(pool)
	devA, devB := auth.NewDeviceID(), auth.NewDeviceID()
	for _, id := range []string{devA, devB} {
		if err := devices.Insert(ctx, auth.ApprovalDevice{ID: id, Tenant: tenantID, Subject: "human-1", Name: "tafs on iPad", Platform: "ios",
			PublicKey: p256(t), CreatedAt: now}); err != nil {
			t.Fatalf("insert device %s: %v", id, err)
		}
	}
	addDev := addDeviceSession(t, store, tenantID, now)
	addDev("dev-a1-"+tenantID, devA, []byte{5})
	addDev("dev-a2-"+tenantID, devA, []byte{6})
	addDev("dev-b-"+tenantID, devB, []byte{7})
	if err := store.RevokeForDevice(ctx, devA, now); err != nil {
		t.Fatal(err)
	}
	keys, _ = store.ApprovalKeysInTenant(ctx, tenantID, now)
	got := map[string]string{}
	for _, k := range keys {
		got[string(k.Key)] = k.DeviceID
	}
	if len(got) != 2 || got["\x02"] != "" || got["\x07"] != devB {
		t.Fatalf("after the first device's revoke: %v", got)
	}
}

// addDeviceSession returns a func that adds a live session signed in by device, with an approval key.
func addDeviceSession(t *testing.T, store *auth.PostgresDeveloperSessionStore, tenantID string, now time.Time) func(id, device string, approval []byte) {
	return func(id, device string, approval []byte) {
		t.Helper()
		gen, _ := auth.NewDevSessionToken()
		if err := store.Insert(context.Background(), auth.DeveloperSession{ID: id, Subject: "human-1", Tenant: tenantID, TokenHash: gen.Hash,
			CreatedAt: now, ExpiresAt: now.Add(time.Hour), DevicePublicKey: []byte{1}, DeviceID: device, ApprovalPublicKey: approval}); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
}

// A voice call's session keeps its purpose, taf and parent; a revoke of its
// parent, by id or by hash, ends it in the same statement; it never takes an
// approval key; and a person has at most one live.
func TestPostgresDeveloperSessionStore_VoiceSession(t *testing.T) {
	pool := requirePostgres(t)
	if err := auth.ApplyDeveloperSessionsSchema(context.Background(), pool); err != nil {
		t.Fatalf("ApplyDeveloperSessionsSchema: %v", err)
	}
	truncateDevSessions(t, pool)
	tenantID := tenant.NewID()
	seedTenant(t, pool, tenantID)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	insert := func(id, parent string) auth.GeneratedDevSession {
		t.Helper()
		gen, _ := auth.NewDevSessionToken()
		s := auth.DeveloperSession{ID: id, Subject: "human-1", Tenant: tenantID, TokenHash: gen.Hash, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
		if parent != "" {
			s.Label, s.ExpiresAt, s.ApprovalMode = auth.VoiceSessionLabel, now.Add(auth.VoiceSessionTTL), auth.ApprovalModeView
			s.Purpose, s.TafID, s.ParentID = auth.SessionPurposeVoice, "taf_outlook", parent
		}
		if err := store.Insert(ctx, s); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
		return gen
	}
	phone := insert("phone-"+tenantID, "")
	voice := insert("voice-"+tenantID, "phone-"+tenantID)

	got, err := store.GetByID(ctx, "voice-"+tenantID, now)
	if err != nil || got.Purpose != auth.SessionPurposeVoice || got.TafID != "taf_outlook" || got.ParentID != "phone-"+tenantID {
		t.Fatalf("voice session read back: %v %+v", err, got)
	}
	if p, err := store.GetByHash(ctx, phone.Hash, now); err != nil || p.Purpose != "" || p.TafID != "" || p.ParentID != "" {
		t.Errorf("the phone's session read back: %v %+v", err, p)
	}
	if live, open, err := store.LiveVoiceSession(ctx, tenantID, "human-1", now); err != nil || !open || live.ID != "voice-"+tenantID {
		t.Errorf("the live call: %v %v %q", err, open, live.ID)
	}
	if _, open, _ := store.LiveVoiceSession(ctx, tenantID, "human-1", now.Add(auth.VoiceSessionTTL)); open {
		t.Error("a call past its 11 minutes reads as open")
	}
	if _, err := store.SetApprovalKey(ctx, "voice-"+tenantID, []byte{1}, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Errorf("SetApprovalKey on a voice session: %v", err)
	}
	if _, err := store.ReplaceApprovalKey(ctx, "voice-"+tenantID, []byte{1}, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Errorf("ReplaceApprovalKey on a voice session: %v", err)
	}

	// The parent's sign-out (by hash) ends the call's session.
	if err := store.RevokeByHash(ctx, phone.Hash, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetByHash(ctx, voice.Hash, now); !errors.Is(err, auth.ErrDevSessionRevoked) {
		t.Errorf("voice session after its parent's sign-out: %v", err)
	}
	if _, open, _ := store.LiveVoiceSession(ctx, tenantID, "human-1", now); open {
		t.Error("an ended call reads as open")
	}

	// Revoking a parent by id does the same.
	insert("phone2-"+tenantID, "")
	voice2 := insert("voice2-"+tenantID, "phone2-"+tenantID)
	if err := store.Revoke(ctx, "phone2-"+tenantID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetByHash(ctx, voice2.Hash, now); !errors.Is(err, auth.ErrDevSessionRevoked) {
		t.Errorf("voice session after its parent's revoke: %v", err)
	}
	if _, err := store.GetByID(ctx, "nope-"+tenantID, now); !errors.Is(err, auth.ErrDevSessionNotFound) {
		t.Errorf("GetByID unknown: %v", err)
	}
}
