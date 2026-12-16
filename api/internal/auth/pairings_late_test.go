package auth_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
)

// checkLateClaims: a computer's latest claimed pairing is found by its key on its own account only;
// a claimed pairing is finished late once, and given back when its session couldn't be kept; an
// already_paired refusal keeps the pairing it names.
func checkLateClaims(t *testing.T, store auth.PairingStore, tenantID, otherTenant string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	key := p256(t)
	pairing := func(tenantID string, created time.Time, i byte) auth.Pairing {
		nonce := bytes.Repeat([]byte{i}, 32)
		nonce[0], nonce[1] = byte(now.UnixNano()), byte(now.UnixNano()>>8)
		return auth.Pairing{ID: auth.NewPairingID(), Tenant: tenantID, Subject: "human-1", ApprovedBy: "dev_phone", PublicKey: key,
			Name: "a computer", Platform: "linux", Kind: "hello", NonceHash: nonce, Expires: created.Add(5 * time.Minute), CreatedAt: created}
	}
	older, latest, unclaimed := pairing(tenantID, now.Add(-time.Hour), 21), pairing(tenantID, now.Add(-2*time.Minute), 22), pairing(tenantID, now.Add(-time.Minute), 23)
	for _, p := range []auth.Pairing{older, latest, unclaimed} {
		if err := store.Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []auth.Pairing{older, latest} {
		if err := store.Claim(ctx, p.ID, p.CreatedAt.Add(10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := store.LatestClaimed(ctx, tenantID, key); err != nil || got.ID != latest.ID || got.LateClaimedAt != nil {
		t.Fatalf("the key's latest claimed pairing: %+v %v, want %s", got, err, latest.ID)
	}
	if _, err := store.LatestClaimed(ctx, otherTenant, key); !errors.Is(err, auth.ErrPairingNotFound) {
		t.Errorf("another account found this computer's pairing: %v", err)
	}
	if _, err := store.LatestClaimed(ctx, tenantID, p256(t)); !errors.Is(err, auth.ErrPairingNotFound) {
		t.Errorf("another key found this computer's pairing: %v", err)
	}
	if got, err := store.ByID(ctx, latest.ID); err != nil || got.ID != latest.ID || !bytes.Equal(got.PublicKey, key) || got.ClaimedAt == nil {
		t.Fatalf("by id: %+v %v", got, err)
	}
	if _, err := store.ByID(ctx, auth.NewPairingID()); !errors.Is(err, auth.ErrPairingNotFound) {
		t.Errorf("an unknown id: %v", err)
	}

	if err := store.ClaimLate(ctx, unclaimed.ID, now); !errors.Is(err, auth.ErrPairingClaimed) {
		t.Errorf("an unclaimed pairing finished late: %v", err)
	}
	if err := store.ClaimLate(ctx, latest.ID, now); err != nil {
		t.Fatalf("the late claim: %v", err)
	}
	if got, err := store.ByID(ctx, latest.ID); err != nil || got.LateClaimedAt == nil || !got.LateClaimedAt.Equal(now) {
		t.Fatalf("the late claim as kept: %+v %v", got, err)
	}
	if err := store.ClaimLate(ctx, latest.ID, now.Add(time.Second)); !errors.Is(err, auth.ErrPairingClaimed) {
		t.Errorf("a second late claim: %v", err)
	}
	if err := store.UnclaimLate(ctx, latest.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.ClaimLate(ctx, latest.ID, now.Add(2*time.Second)); err != nil {
		t.Errorf("a late claim given back can be made again: %v", err)
	}

	nonce := bytes.Repeat([]byte{24}, 32)
	nonce[0] = byte(now.UnixNano())
	if err := store.Refuse(ctx, auth.PairingRefusal{NonceHash: nonce, PubHash: []byte("pub-hash"), Reason: "already_paired",
		PairingID: latest.ID, Expires: now.Add(5 * time.Minute), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.RefusalByNonce(ctx, nonce, now); err != nil || got.PairingID != latest.ID || got.Reason != "already_paired" {
		t.Fatalf("the refusal as kept: %+v %v", got, err)
	}
	other := bytes.Repeat([]byte{25}, 32)
	other[0] = byte(now.UnixNano())
	if err := store.Refuse(ctx, auth.PairingRefusal{NonceHash: other, PubHash: []byte("pub-hash"), Reason: "key_registered",
		Expires: now.Add(5 * time.Minute), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.RefusalByNonce(ctx, other, now); err != nil || got.PairingID != "" {
		t.Fatalf("a refusal naming no pairing: %+v %v", got, err)
	}
}

func TestMemoryLateClaims(t *testing.T) {
	checkLateClaims(t, auth.NewMemoryPairingStore(), "t_one", "t_two")
}

func TestPostgresLateClaims(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	for _, apply := range []func(context.Context) error{
		func(ctx context.Context) error { return auth.ApplyDeveloperSessionsSchema(ctx, pool) },
		func(ctx context.Context) error { return auth.ApplyDevicesSchema(ctx, pool) },
		func(ctx context.Context) error { return auth.ApplyPairingsSchema(ctx, pool) },
		func(ctx context.Context) error { return auth.ApplyPairingsSchema(ctx, pool) },
	} {
		if err := apply(ctx); err != nil {
			t.Fatal(err)
		}
	}
	tenantID, otherTenant := tenant.NewID(), tenant.NewID()
	seedTenant(t, pool, tenantID)
	seedTenant(t, pool, otherTenant)
	checkLateClaims(t, auth.NewPostgresPairingStore(pool), tenantID, otherTenant)
}
