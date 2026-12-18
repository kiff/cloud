package handlers

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// Invariant: the owner's phone that approves a connection with its approval
// key (planque.request.v1 behind its fingerprint or face, as the owner's
// phone signs planque's calls) gets Setup's read Card for it, as KIFF's own
// device check (/v1/devices/verify) took that approval at the tap. The
// approval key is the device's stronger key: what the device key may approve
// here, it may too. Another device's approval key, or a key no session of
// this device holds, still doesn't check.
// Category: authority
// Attack: an approval signed by another device's approval key, or by a key KIFF never saw, is passed as this device's
// Refused: signature_invalid, and no Card is issued
func TestAConnectionApprovedWithThePhonesApprovalKeyGetsSetupsReadCard(t *testing.T) {
	w := newApprovalCheckWorld(t)
	ak, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ader, _ := x509.MarshalPKIXPublicKey(&ak.PublicKey)
	dder, _ := x509.MarshalPKIXPublicKey(&w.dk.PublicKey)
	if err := w.sessions.Insert(w.ctx, auth.DeveloperSession{ID: "sess-approve", Subject: "alice", Tenant: "t1", TokenHash: sha256.Sum256([]byte("s2")),
		CreatedAt: w.now, ExpiresAt: w.now.Add(24 * time.Hour), DevicePublicKey: dder, DeviceID: w.dev.ID, ApprovalPublicKey: ader}); err != nil {
		t.Fatal(err)
	}
	approve := func(grant string) string {
		sum := sha256.Sum256([]byte(checkApproveBody))
		return strings.Join([]string{"planque.request.v1", "https://planque.kiff.dev", "t1", "POST",
			"/v1/accounts/t1/grants/" + grant + "/approve", hex.EncodeToString(sum[:]), w.now.Add(-time.Minute).Format(time.RFC3339)}, "\n")
	}
	sign := func(k *ecdsa.PrivateKey, msg string) string {
		digest := sha256.Sum256([]byte(msg))
		sig, err := ecdsa.SignASN1(rand.Reader, k, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sig)
	}
	// KIFF's own check at the tap takes it, as the approval key's.
	msg := approve("grt_1")
	sig := sign(ak, msg)
	rr := do(t, w.verify, w.connector, http.MethodPost, "/v1/devices/verify", map[string]string{"device_id": w.dev.ID,
		"message": base64.StdEncoding.EncodeToString([]byte(msg)), "signature": sig, "capability": string(membership.CapToolsConnect)})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"valid":true`) {
		t.Fatalf("verify at the tap: %d %s", rr.Code, rr.Body.String())
	}
	// A key no session of this device holds, and another device's key: refused.
	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if code := w.readsCard("grt_1", w.dev, msg, sign(stranger, msg)); code != http.StatusForbidden {
		t.Errorf("a key KIFF never saw: %d, want 403", code)
	}
	if code := w.readsCard("grt_1", w.dev, msg, sign(w.ok, msg)); code != http.StatusForbidden {
		t.Errorf("another device's key: %d, want 403", code)
	}
	// The phone's approval key: Setup's read Card is issued.
	if code := w.readsCard("grt_1", w.dev, msg, sig); code != http.StatusCreated {
		t.Fatalf("the phone's approval key: %d, want 201", code)
	}
}
