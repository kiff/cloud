package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a computer that a phone added is that person's only until it signs out: its key came with the pairing and goes with it
// Category: sign-in
// Attack: a computer is signed out, and sold or lent; whoever signs in on it takes up the old device, with nobody told, and it can't be added anew
// Refused: its sign-out removes it, by itself or everywhere; adding it again makes a new device. One that signed in by itself, and the phone, stay the same
func TestAPairedComputerGoesAtItsSignOut(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{"its own": "/v1/auth/device/logout", "everywhere": "/v1/auth/device/logout?all=true"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			r := newPairRig(t)
			// Another computer of theirs, which signed in by itself.
			_, own := p256(t)
			if err := r.devices.Insert(ctx, auth.ApprovalDevice{ID: "dev_own", Tenant: r.phone.Tenant, Subject: r.phone.Subject, Name: "Ana's Mac", Platform: "macos", PublicKey: own, CreatedAt: r.now}); err != nil {
				t.Fatal(err)
			}
			gen, _ := auth.NewDevSessionToken()
			if err := r.sessions.Insert(ctx, auth.DeveloperSession{ID: "sess-own", Subject: r.phone.Subject, Tenant: r.phone.Tenant, DeviceID: "dev_own", TokenHash: gen.Hash, CreatedAt: r.now, ExpiresAt: r.now.AddDate(0, 0, 90)}); err != nil {
				t.Fatal(err)
			}
			pair := func() (id, token string) {
				q := r.qr()
				if code, out := r.approve(q); code != http.StatusOK && code != http.StatusCreated || out["status"] == "already_paired" {
					t.Fatalf("adding it: %d %v", code, out)
				}
				code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey)
				if token, _ = out["access_token"].(string); token == "" {
					token, _ = out["token"].(string)
				}
				d, err := r.devices.FindByKey(ctx, r.phone.Tenant, r.phone.Subject, r.pcDER)
				if code != http.StatusOK || token == "" || err != nil {
					t.Fatalf("its claim: %d %v, %v", code, out, err)
				}
				return d.ID, token
			}
			signOut := func(device, token string) {
				req := httptest.NewRequest(http.MethodPost, path, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				withFakeIdentity(r.inner, auth.Identity{Subject: r.phone.Subject, Tenant: r.phone.Tenant, Method: auth.MethodDeveloper, DeviceID: device, DeviceSessionID: "s-" + device}).ServeHTTP(rec, req)
				if rec.Code != http.StatusNoContent {
					t.Fatalf("sign out: %d %s", rec.Code, rec.Body)
				}
			}
			id, token := pair()
			signOut(id, token)
			if d, err := r.devices.Get(ctx, id); err != nil || !d.IsRevoked() {
				t.Fatalf("signed out, and still theirs: %+v %v", d, err)
			}
			if again, _ := pair(); again == id {
				t.Error("added again, and it's the old device")
			}
			signOut("dev_own", gen.Plaintext)
			for _, stays := range []string{"dev_own", r.phone.DeviceID} {
				if d, err := r.devices.Get(ctx, stays); err != nil || d.IsRevoked() {
					t.Errorf("%s went at a sign-out: %+v %v", stays, d, err)
				}
			}
		})
	}
}
