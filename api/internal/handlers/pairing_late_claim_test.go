package handlers_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// A computer whose claim landed but whose answer never reached it is the
// person's device, with a session it never got. It shows a new code with
// the same key, and the phone's approve of it says already_paired and
// writes nothing. When the computer claims that code, proving the device's
// own key over the code's nonce, KIFF finishes the pairing it already made:
// a new session for the same device, the lost one ended, no second device.
// Only while the first code would still be valid, and only once; past
// that, the orphan is revoked by KIFF, so the next code pairs anew.

// lostAnswer pairs the rig's computer through the real flow and drops the
// claim's answer, as a lost response does. It returns the device's id and
// the lost token's hash.
func lostAnswer(t *testing.T, r *pairRig) (string, [32]byte) {
	t.Helper()
	q := r.qr()
	if code, out := r.approve(q); code != http.StatusCreated {
		t.Fatalf("the first approve: %d %v", code, out)
	}
	code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey)
	token, _ := out["access_token"].(string)
	device, _ := out["device_id"].(string)
	if code != http.StatusOK || token == "" || device == "" {
		t.Fatalf("the first claim: %d %v", code, out)
	}
	return device, sha256.Sum256([]byte(token))
}

// liveDevicesWithKey counts the person's live devices holding the rig's
// computer key.
func liveDevicesWithKey(t *testing.T, r *pairRig) int {
	t.Helper()
	live, err := r.devices.ListActive(context.Background(), "tenant-1", "user-abc")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range live {
		if string(d.PublicKey) == string(r.pcDER) {
			n++
		}
	}
	return n
}

// Invariant: a late claim proving the device's own key, within the first code's validity, gets a session for the device the first claim made, once; the lost session is ended and no second device exists
// Category: authority
// Attack: a second claim of the same code, or of a later code, mints another session for the same computer
// Refused: the second late claim says already_paired
func TestALateClaimFinishesTheComputerAlreadyPairedOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newPairRig(t)
	device, lost := lostAnswer(t, r)
	q := r.qr()
	nonce := q["nonce"].(string)
	if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
		t.Fatalf("the second code's approve: %d %v", code, out)
	}
	code, out := r.claim(nonce, r.pcDER, r.pcKey)
	if code != http.StatusOK || out["access_token"] == nil || out["device_id"] != device {
		t.Fatalf("the late claim: %d %v, want 200 with a token for %s", code, out, device)
	}
	if n := liveDevicesWithKey(t, r); n != 1 {
		t.Fatalf("the computer's live devices: %d, want 1", n)
	}
	if _, err := r.sessions.GetByHash(ctx, lost, r.now); !errors.Is(err, auth.ErrDevSessionRevoked) {
		t.Fatalf("the session whose answer was lost: %v, want revoked", err)
	}
	// Once: the same code again, and a third code, say already_paired.
	if code, out := r.claim(nonce, r.pcDER, r.pcKey); code != http.StatusConflict || out["error"] != "already_paired" {
		t.Fatalf("a second claim of the same code: %d %v", code, out)
	}
	third := r.qr()
	if code, out := r.approve(third); code != http.StatusOK || out["status"] != "already_paired" {
		t.Fatalf("a third code's approve: %d %v", code, out)
	}
	if code, out := r.claim(third["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusConflict || out["error"] != "already_paired" {
		t.Fatalf("a third code's claim: %d %v", code, out)
	}
}

// Invariant: past the first code's validity a late claim gets no session; KIFF revokes the orphan device itself, so the next code pairs anew as one device
// Category: authority
// Attack: a key copied off the computer long after its pairing claims a session for the person's device
// Refused: already_paired with no session, and the device revoked
func TestALateClaimPastTheFirstCodeRevokesTheOrphan(t *testing.T) {
	t.Parallel()
	r := newPairRig(t)
	device, _ := lostAnswer(t, r)
	r.now = r.now.Add(6 * time.Minute)
	q := r.qr()
	if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
		t.Fatalf("the late code's approve: %d %v", code, out)
	}
	if code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusConflict || out["error"] != "already_paired" || out["access_token"] != nil {
		t.Fatalf("a claim past the first code's validity: %d %v", code, out)
	}
	if d, err := r.devices.Get(context.Background(), device); err != nil || !d.IsRevoked() {
		t.Fatalf("the orphan device: %v revoked=%v, want revoked by KIFF", err, d.IsRevoked())
	}
	next := r.qr()
	if code, out := r.approve(next); code != http.StatusCreated {
		t.Fatalf("the next code's approve: %d %v", code, out)
	}
	if code, out := r.claim(next["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusOK {
		t.Fatalf("the next code's claim: %d %v", code, out)
	}
	if n := liveDevicesWithKey(t, r); n != 1 {
		t.Fatalf("the computer's live devices: %d, want 1", n)
	}
}

// Invariant: a computer whose claim came in the minute after a last-second yes, and whose answer was lost, still finishes its pairing with its next code
// Category: authority
// Attack: a key copied off the computer claims a session for its device once that minute is over
// Refused: already_paired with no session, and the device revoked
func TestALateClaimHasTheMinuteTheYesGave(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		after time.Duration
		code  int
	}{{30 * time.Second, http.StatusOK}, {auth.ClaimAfterYes + time.Second, http.StatusConflict}} {
		r := newPairRig(t)
		first := r.qr()
		r.now = r.now.Add(5*time.Minute - time.Second)
		if code, out := r.approve(first); code != http.StatusCreated {
			t.Fatalf("a yes one second before the end: %d %v", code, out)
		}
		yes := r.now
		r.now = yes.Add(4 * time.Second)
		if code, out := r.claim(first["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusOK {
			t.Fatalf("the claim whose answer is lost: %d %v", code, out)
		}
		r.now = yes.Add(c.after)
		next := r.qr()
		if code, out := r.approve(next); code != http.StatusOK || out["status"] != "already_paired" {
			t.Fatalf("the next code's approve: %d %v", code, out)
		}
		if code, out := r.claim(next["nonce"].(string), r.pcDER, r.pcKey); code != c.code || (out["access_token"] != nil) != (c.code == http.StatusOK) {
			t.Errorf("%s after the yes: %d %v, want %d", c.after, code, out, c.code)
		}
	}
}

// Invariant: only a claim proving the device's own key over this code's nonce finishes it; another key, another account or a removed approver gets nothing
// Category: authority
// Attack: someone who saw the QR claims with their own key, plants their own account's key, or claims after the approving phone was removed
// Refused: authorization_pending, or approver_removed, and no session
func TestALateClaimNeedsTheDevicesOwnProof(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("another key", func(t *testing.T) {
		t.Parallel()
		r := newPairRig(t)
		lostAnswer(t, r)
		q := r.qr()
		nonce := q["nonce"].(string)
		if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
			t.Fatalf("the approve: %d %v", code, out)
		}
		otherKey, otherDER := p256(t)
		if code, out := r.claim(nonce, otherDER, otherKey); code != http.StatusBadRequest || out["error"] != "authorization_pending" {
			t.Fatalf("a claim with another key: %d %v", code, out)
		}
		if code, out := r.claim(nonce, r.pcDER, otherKey); code != http.StatusBadRequest || out["error"] != "authorization_pending" {
			t.Fatalf("the computer's pub, signed by another key: %d %v", code, out)
		}
	})

	t.Run("another account's key", func(t *testing.T) {
		t.Parallel()
		r := newPairRig(t)
		lostAnswer(t, r)
		q := r.qr()
		_, devDER := p256(t)
		appKey, appDER := p256(t)
		mallory := auth.Identity{Subject: "mallory", Tenant: "tenant-2", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
			DeviceKey: devDER, DeviceSessionID: "sess-mallory", DeviceID: "dev_mallory", ApprovalKey: appDER}
		if err := r.devices.Insert(ctx, auth.ApprovalDevice{ID: mallory.DeviceID, Tenant: mallory.Tenant, Subject: mallory.Subject,
			Name: "mallory's phone", Platform: "android", Kind: auth.DeviceOther, PublicKey: devDER, CreatedAt: r.now}); err != nil {
			t.Fatal(err)
		}
		planted := maps.Clone(q)
		planted["pub"] = b64url(devDER)
		if code, out := r.approveAs(mallory, appKey, planted); code != http.StatusOK || out["status"] != "already_paired" {
			t.Fatalf("mallory's approve: %d %v", code, out)
		}
		if code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusBadRequest || out["error"] != "authorization_pending" {
			t.Fatalf("the real computer's claim after mallory's approve: %d %v", code, out)
		}
	})

	t.Run("the approving phone removed", func(t *testing.T) {
		t.Parallel()
		r := newPairRig(t)
		lostAnswer(t, r)
		q := r.qr()
		if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
			t.Fatalf("the approve: %d %v", code, out)
		}
		if err := r.devices.Revoke(ctx, r.phone.DeviceID, r.now); err != nil {
			t.Fatal(err)
		}
		if code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusForbidden || out["error"] != "approver_removed" {
			t.Fatalf("the claim after the phone was removed: %d %v", code, out)
		}
	})

	t.Run("the computer removed after the refusal", func(t *testing.T) {
		t.Parallel()
		r := newPairRig(t)
		device, _ := lostAnswer(t, r)
		q := r.qr()
		if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
			t.Fatalf("the approve: %d %v", code, out)
		}
		// The person removes the computer while its code is still valid.
		if err := r.devices.Revoke(ctx, device, r.now); err != nil {
			t.Fatal(err)
		}
		code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey)
		if code != http.StatusConflict || out["error"] != "already_paired" || out["access_token"] != nil || out["device_id"] != nil {
			t.Fatalf("the claim after the computer was removed: %d %v", code, out)
		}
		if n := liveDevicesWithKey(t, r); n != 0 {
			t.Fatalf("live devices with the computer's key: %d, want 0", n)
		}
		// Removed, its key pairs anew with the next code.
		next := r.qr()
		if code, out := r.approve(next); code != http.StatusCreated {
			t.Fatalf("the next code's approve: %d %v", code, out)
		}
		if code, out := r.claim(next["nonce"].(string), r.pcDER, r.pcKey); code != http.StatusOK || out["device_id"] == device {
			t.Fatalf("the next code's claim: %d %v", code, out)
		}
	})
}

// Invariant: a late claim is only for a device that was never used; a computer that got its answer and used its device is left as it is
// Category: authority
// Attack: a computer that paired and has been in use shows a code again (a stale screen, a second Pair press), inside or past the first code's window
// Refused: already_paired with no session, and the device in use not revoked
func TestALateClaimLeavesAUsedDeviceAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		after time.Duration
	}{{"inside the first code's window", time.Minute}, {"past the first code's window", 6 * time.Minute}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newPairRig(t)
			device, _ := lostAnswer(t, r)
			// The computer got its answer after all and used its device.
			if err := r.devices.Touch(ctx, device, r.now.Add(30*time.Second)); err != nil {
				t.Fatal(err)
			}
			r.now = r.now.Add(tc.after)
			q := r.qr()
			if code, out := r.approve(q); code != http.StatusOK || out["status"] != "already_paired" {
				t.Fatalf("the approve: %d %v", code, out)
			}
			code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey)
			if code != http.StatusConflict || out["error"] != "already_paired" || out["access_token"] != nil || out["device_id"] != nil {
				t.Fatalf("the used device's claim: %d %v", code, out)
			}
			if d, err := r.devices.Get(ctx, device); err != nil || d.IsRevoked() {
				t.Fatalf("the device in use: %v revoked=%v, want left as it is", err, d.IsRevoked())
			}
			if n := liveDevicesWithKey(t, r); n != 1 {
				t.Fatalf("live devices with the computer's key: %d, want 1", n)
			}
		})
	}
}
