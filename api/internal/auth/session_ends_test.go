package auth_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/pgschema"
	"github.com/kiff/cloud/api/internal/tenant"
)

// endsStore is a session store that tells its sessions' ends.
type endsStore interface {
	auth.DeveloperSessionStore
	auth.SessionEnds
}

// endsToTell reads the ends to tell for the given accounts only, as ids.
func endsToTell(t *testing.T, store endsStore, now time.Time, tenants ...string) []string {
	t.Helper()
	ss, err := store.EndsToTell(context.Background(), now, 10000)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range ss {
		if slices.Contains(tenants, s.Tenant) {
			ids = append(ids, s.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

// tellAll marks what endsToTell read as told at now.
func tellAll(t *testing.T, store endsStore, now time.Time, tenants ...string) []string {
	t.Helper()
	ids := endsToTell(t, store, now, tenants...)
	if err := store.MarkEndsTold(context.Background(), ids, now); err != nil {
		t.Fatal(err)
	}
	return ids
}

func p256Key(t *testing.T) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// sessionEndsScenario ends sessions every way a session ends, and checks
// that each session a device signed in is told once, at its end, and that
// a voice call's session and one with no device are never told. a and b are
// two accounts; addDevice makes the approval device a session names.
func sessionEndsScenario(t *testing.T, store endsStore, a, b string, addDevice func(id, tenant, subject string)) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	key := p256Key(t)
	n := 0
	insert := func(s auth.DeveloperSession) auth.DeveloperSession {
		t.Helper()
		n++
		gen, err := auth.NewDevSessionToken()
		if err != nil {
			t.Fatal(err)
		}
		s.ID = s.ID + "-" + a
		s.TokenHash = gen.Hash
		if s.CreatedAt.IsZero() {
			s.CreatedAt = now.Add(-time.Hour)
		}
		if s.ExpiresAt.IsZero() {
			s.ExpiresAt = now.Add(24 * time.Hour)
		}
		if s.Tenant == "" {
			s.Tenant = a
		}
		if s.Label == "" {
			s.Label = "tafs on a phone"
		}
		if err := store.Insert(ctx, s); err != nil {
			t.Fatalf("insert %s: %v", s.ID, err)
		}
		return s
	}
	addDevice("dev_e-"+a, a, "eve")
	signedOut := insert(auth.DeveloperSession{ID: "signed-out", Subject: "ana", DevicePublicKey: key})
	byToken := insert(auth.DeveloperSession{ID: "by-token", Subject: "ana", DevicePublicKey: key})
	bo1 := insert(auth.DeveloperSession{ID: "bo-1", Subject: "bo-" + a, DevicePublicKey: key})
	bo2 := insert(auth.DeveloperSession{ID: "bo-2", Subject: "bo-" + a, DevicePublicKey: key})
	other := insert(auth.DeveloperSession{ID: "other-account", Tenant: b, Subject: "cy", DevicePublicKey: key})
	removed := insert(auth.DeveloperSession{ID: "device-removed", Subject: "eve", DeviceID: "dev_e-" + a, DevicePublicKey: key})
	expired := insert(auth.DeveloperSession{ID: "expired", Subject: "ana", DevicePublicKey: key, ExpiresAt: now.Add(-time.Minute)})
	live := insert(auth.DeveloperSession{ID: "live", Subject: "ana", DevicePublicKey: key})
	later := insert(auth.DeveloperSession{ID: "expires-later", Subject: "ana", DevicePublicKey: key, ExpiresAt: now.Add(5 * time.Minute)})
	cli := insert(auth.DeveloperSession{ID: "cli", Subject: "ana", Label: "laptop"})
	// A voice call's session carries the phone's key and has ended, so only
	// its purpose keeps it out.
	voice := insert(auth.DeveloperSession{ID: "voice", Subject: "ana", Purpose: auth.SessionPurposeVoice, ParentID: signedOut.ID,
		TafID: "taf-1", AgentID: "agent-1", DevicePublicKey: key, ExpiresAt: now.Add(-2 * time.Minute)})

	if got := endsToTell(t, store, now, a, b); !slices.Equal(got, []string{expired.ID}) {
		t.Fatalf("before any sign-out, only the expired session is to tell: %v", got)
	}
	at := now.Add(-30 * time.Second)
	if err := store.Revoke(ctx, signedOut.ID, at); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeByHash(ctx, byToken.TokenHash, at); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RevokeAllForSubject(ctx, "bo-"+a, at); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeAllForTenant(ctx, b, at); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeForDevice(ctx, "dev_e-"+a, at); err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(ctx, cli.ID, at); err != nil {
		t.Fatal(err)
	}
	want := []string{bo1.ID, bo2.ID, byToken.ID, removed.ID, expired.ID, other.ID, signedOut.ID}
	sort.Strings(want)
	if got := tellAll(t, store, now, a, b); !slices.Equal(got, want) {
		t.Fatalf("told %v, want every ended session a device signed in, never the voice call's (%s) or the CLI's (%s): %v",
			got, voice.ID, cli.ID, want)
	}
	if got := endsToTell(t, store, now, a, b); len(got) != 0 {
		t.Fatalf("told twice: %v", got)
	}
	// Revoking a session already told for its expiry tells nothing more.
	if err := store.Revoke(ctx, expired.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := endsToTell(t, store, now.Add(2*time.Minute), a, b); len(got) != 0 {
		t.Fatalf("an expired session revoked later is told again: %v", got)
	}
	// A session that ends later is told then, not before.
	if err := store.Revoke(ctx, live.ID, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := endsToTell(t, store, now.Add(time.Minute), a, b); len(got) != 0 {
		t.Fatalf("told before its end: %v", got)
	}
	if got := tellAll(t, store, now.Add(3*time.Minute), a, b); !slices.Equal(got, []string{live.ID}) {
		t.Fatalf("at 3 minutes: %v, want %s", got, live.ID)
	}
	if got := tellAll(t, store, now.Add(6*time.Minute), a, b); !slices.Equal(got, []string{later.ID}) {
		t.Fatalf("at 6 minutes: %v, want %s, which expired at 5", got, later.ID)
	}
}

func TestMemorySessionEndsAreToldOnceEachWay(t *testing.T) {
	t.Parallel()
	sessionEndsScenario(t, auth.NewMemoryDeveloperSessionStore(), "t-a", "t-b", func(string, string, string) {})
}

func TestPostgresSessionEndsAreToldOnceEachWay(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyDeveloperSessionsSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := auth.ApplyDevicesSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	a, b := tenant.NewID(), tenant.NewID()
	seedTenant(t, pool, a)
	seedTenant(t, pool, b)
	devices := auth.NewPostgresDeviceStore(pool)
	sessionEndsScenario(t, auth.NewPostgresDeveloperSessionStore(pool), a, b, func(id, tenantID, subject string) {
		if err := devices.Insert(ctx, auth.ApprovalDevice{ID: id, Tenant: tenantID, Subject: subject, Name: "phone", Platform: "ios",
			PublicKey: p256Key(t), CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	})
}

// When the told mark first comes, the sessions already there count as told
// up to then: an end before it isn't told (no app backend recorded a
// session yet), and a session still live then is told when it ends.
func TestPostgresSessionsHereBeforeTheMarkAreToldOnlyForLaterEnds(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	if err := auth.ApplyDeveloperSessionsSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE cloud_meta.developer_sessions DROP COLUMN IF EXISTS end_told_at`); err != nil {
		t.Fatal(err)
	}
	a := tenant.NewID()
	seedTenant(t, pool, a)
	store := auth.NewPostgresDeveloperSessionStore(pool)
	now := time.Now().UTC().Truncate(time.Second)
	key := p256Key(t)
	mk := func(id string) auth.DeveloperSession {
		gen, _ := auth.NewDevSessionToken()
		s := auth.DeveloperSession{ID: id + "-" + a, Subject: "ana", Tenant: a, Label: "phone", TokenHash: gen.Hash,
			CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(24 * time.Hour), DevicePublicKey: key}
		if err := store.Insert(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	ended, live := mk("ended-before"), mk("live-then")
	if err := store.Revoke(ctx, ended.ID, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := pgschema.Forget(ctx, pool, "auth/developer_sessions"); err != nil {
		t.Fatal(err)
	}
	if err := auth.ApplyDeveloperSessionsSchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := endsToTell(t, store, now.Add(time.Minute), a); len(got) != 0 {
		t.Fatalf("a session that ended before the mark came is told: %v", got)
	}
	if err := store.Revoke(ctx, live.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := endsToTell(t, store, now.Add(2*time.Minute), a); !slices.Equal(got, []string{live.ID}) {
		t.Fatalf("a session live when the mark came, ended after: %v, want %s", got, live.ID)
	}
	fresh := mk("made-after")
	if err := store.Revoke(ctx, fresh.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := endsToTell(t, store, now.Add(2*time.Minute), a); !slices.Equal(got, []string{fresh.ID, live.ID}) && !slices.Equal(got, []string{live.ID, fresh.ID}) {
		t.Fatalf("a session made after the mark came, ended: %v", got)
	}
}
