package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// opsHeader is a PasskeyAssertionHeader for a, signed at at.
func opsHeader(t *testing.T, at string, a Assertion, extra string) string {
	t.Helper()
	raw, _ := json.Marshal(a)
	return "t=" + at + ",a=" + base64.RawURLEncoding.EncodeToString(raw) + extra
}

// Invariant: a money write in /ops is approved only by the operator's own account passkey, for exactly that request, now
// Category: security
// Attack: a stolen operator session sets a rate or grants credits without the operator; an approval for one request
// replayed on another; a computer's own passkey, another person's, a removed one, an old one, or one made on another
// origin approving it
// Refused: each answers ErrOpsPasskey; only the operator's account passkey, user verified, on app.kiff.dev, over this
// request's kiff.request.v1 within five minutes, verifies, and it answers a replay identity to spend once
func TestVerifyOpsPasskey(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	at := now.Add(-time.Minute).Format(time.RFC3339)
	body := sha256.Sum256([]byte(`{"rate":20}`))
	bodyHex := hex.EncodeToString(body[:])
	const uri = "/v1/ops/tenants/t_cust/discount"
	op := Identity{Tenant: "t_acme", Subject: "user_op"}
	c, key := newCeremony(t, requestMessage(op.Tenant, "POST", uri, bodyHex, at))
	c.origin = "https://app.kiff.dev"
	store := NewMemoryPasskeyStore()
	if err := store.Insert(ctx, StoredPasskey{Passkey: key, Subject: op.Subject, KeyID: "pk_1", Name: "Mac"}); err != nil {
		t.Fatal(err)
	}

	used, until, err := VerifyOpsPasskey(ctx, store, OpsRelyingParty, op, "POST", uri, bodyHex, opsHeader(t, at, c.assert(t), ""), now)
	if err != nil || len(used) != 32 || !until.Equal(now.Add(-time.Minute).Add(MaxAnswerSkew)) {
		t.Fatalf("the operator's passkey: %x %v %v", used, until, err)
	}

	refused := func(name string, id Identity, method, path, sum, header string, when time.Time) {
		t.Helper()
		if _, _, err := VerifyOpsPasskey(ctx, store, OpsRelyingParty, id, method, path, sum, header, when); !errors.Is(err, ErrOpsPasskey) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	good := opsHeader(t, at, c.assert(t), "")
	refused("no header", op, "POST", uri, bodyHex, "", now)
	refused("another body", op, "POST", uri, hex.EncodeToString(make([]byte, 32)), good, now)
	refused("another account's discount", op, "POST", "/v1/ops/tenants/t_other/discount", bodyHex, good, now)
	refused("another method", op, "DELETE", uri, bodyHex, good, now)
	refused("too old", op, "POST", uri, bodyHex, good, now.Add(MaxAnswerSkew))
	refused("another person on the account", Identity{Tenant: op.Tenant, Subject: "user_other"}, "POST", uri, bodyHex, good, now)
	refused("approving two at once", op, "POST", uri, bodyHex, opsHeader(t, at, c.assert(t), ",with=sha256:"+bodyHex), now)
	kiffOrigin := c
	kiffOrigin.origin = "https://kiff.dev"
	refused("a ceremony on kiff.dev, not the console", op, "POST", uri, bodyHex, opsHeader(t, at, kiffOrigin.assert(t), ""), now)
	unverified := c
	unverified.flags = flagUserPresent
	refused("no user verification", op, "POST", uri, bodyHex, opsHeader(t, at, unverified.assert(t), ""), now)

	// A computer's own passkey counts for its device's session only, never in /ops.
	own := NewMemoryPasskeyStore()
	_ = own.Insert(ctx, StoredPasskey{Passkey: key, Subject: op.Subject, DeviceID: "dev_1"})
	if _, _, err := VerifyOpsPasskey(ctx, own, OpsRelyingParty, op, "POST", uri, bodyHex, good, now); !errors.Is(err, ErrOpsPasskey) {
		t.Fatalf("a computer's own passkey: %v", err)
	}
	// Removed: refused.
	gone := NewMemoryPasskeyStore()
	removed := now.Add(-time.Hour)
	_ = gone.Insert(ctx, StoredPasskey{Passkey: key, Subject: op.Subject, RevokedAt: &removed})
	if _, _, err := VerifyOpsPasskey(ctx, gone, OpsRelyingParty, op, "POST", uri, bodyHex, good, now); !errors.Is(err, ErrOpsPasskey) {
		t.Fatalf("a removed passkey: %v", err)
	}
	// No store at all: refused, never let through.
	if _, _, err := VerifyOpsPasskey(ctx, nil, OpsRelyingParty, op, "POST", uri, bodyHex, good, now); !errors.Is(err, ErrOpsPasskey) {
		t.Fatalf("no store: %v", err)
	}
}
