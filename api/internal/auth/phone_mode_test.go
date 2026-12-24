package auth

import (
	"crypto/elliptic"
	"errors"
	"net/http"
	"testing"
	"time"
)

// Add this Mac (design/add-this-mac.md): a computer paired in phone mode
// approves nothing itself. It asks its phone, and only while that phone
// stands: removed, moved to another person, or a key in software, and the
// computer reads as view.
func TestAComputerInPhoneModeAsksThroughItsPhoneWhileItStands(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	_, pub := testDeviceKey(t, elliptic.P256())
	der, _ := ParseDeviceKey(pub)
	m := ApprovalDevice{ID: NewDeviceID(), Tenant: "tenant-9", Subject: "human-1", Name: "Ana's Mac", Platform: "macos", PublicKey: der, CreatedAt: r.now}
	if err := r.devices.Insert(r.ctx, m); err != nil {
		t.Fatal(err)
	}
	session := func(id, through string) GeneratedDevSession {
		gen, _ := NewDevSessionToken()
		if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: id, Subject: "human-1", Tenant: "tenant-9", TokenHash: gen.Hash,
			CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DevicePublicKey: der, DeviceID: m.ID,
			ApprovalMode: ApprovalModePhone, ApprovesThrough: through}); err != nil {
			t.Fatal(err)
		}
		return gen
	}
	tok := session("sess-mac", r.phone.ID)
	got, rec := r.serve(http.MethodGet, "/v1/me", tok.Plaintext)
	if rec.Code != http.StatusOK || got.ApprovalMode != ApprovalModePhone || got.ApprovesThrough != r.phone.ID {
		t.Fatalf("phone mode: %d %q %q", rec.Code, got.ApprovalMode, got.ApprovesThrough)
	}
	if !got.ViewOnly() || got.ShownApprovalMode() != ApprovalModePhone || got.ApprovalKey != nil {
		t.Errorf("a computer in phone mode approves itself: view %v, shown %q", got.ViewOnly(), got.ShownApprovalMode())
	}
	// It never takes an approval key of its own.
	if _, err := r.sessions.SetApprovalKey(r.ctx, "sess-mac", der, r.now); !errors.Is(err, ErrApprovesThroughPhone) {
		t.Errorf("an approval key set on a phone-mode session: %v", err)
	}
	if _, err := r.sessions.ReplaceApprovalKey(r.ctx, "sess-mac", der, r.now); !errors.Is(err, ErrApprovesThroughPhone) {
		t.Errorf("an approval key replaced on a phone-mode session: %v", err)
	}
	// A session that names itself, or no phone, asks nothing.
	for id, through := range map[string]string{"sess-self": m.ID, "sess-none": ""} {
		tok := session(id, through)
		if got, _ := r.serve(http.MethodGet, "/v1/me", tok.Plaintext); got.ApprovalMode != ApprovalModeView || got.ApprovesThrough != "" {
			t.Errorf("%s: %q %q", id, got.ApprovalMode, got.ApprovesThrough)
		}
	}
	// Another person's phone, one with its key in software, or one on another account isn't one.
	_, opub := testDeviceKey(t, elliptic.P256())
	oder, _ := ParseDeviceKey(opub)
	for _, d := range []ApprovalDevice{
		{ID: NewDeviceID(), Tenant: "tenant-9", Subject: "human-2", Name: "Bo's phone", Platform: "android", PublicKey: oder, CreatedAt: r.now},
		{ID: NewDeviceID(), Tenant: "tenant-9", Subject: "human-1", Name: "soft phone", Platform: "android", PublicKey: oder, KeyStore: KeyStoreSoftware, CreatedAt: r.now},
		// The same person's phone on another account they belong to: not this account's.
		{ID: NewDeviceID(), Tenant: "tenant-other", Subject: "human-1", Name: "other account's phone", Platform: "ios", PublicKey: oder, HasApprovalKey: true, CreatedAt: r.now},
	} {
		if err := r.devices.Insert(r.ctx, d); err != nil {
			t.Fatal(err)
		}
		tok := session("sess-"+d.Name, d.ID)
		if got, _ := r.serve(http.MethodGet, "/v1/me", tok.Plaintext); got.ApprovalMode != ApprovalModeView || got.ApprovesThrough != "" {
			t.Errorf("through %s: %q %q", d.Name, got.ApprovalMode, got.ApprovesThrough)
		}
	}
	// The phone removed: the computer reads as view at once.
	if err := r.devices.Revoke(r.ctx, r.phone.ID, r.now); err != nil {
		t.Fatal(err)
	}
	got, rec = r.serve(http.MethodGet, "/v1/me", tok.Plaintext)
	if rec.Code != http.StatusOK || got.ApprovalMode != ApprovalModeView || got.ApprovesThrough != "" || !got.ViewOnly() || !got.PhoneAway {
		t.Errorf("after the phone's removal: %d %q %q", rec.Code, got.ApprovalMode, got.ApprovesThrough)
	}
	// Another phone of theirs, signed in, with an app that says who asks: the computer asks that one, and needs no joining again.
	_, npub := testDeviceKey(t, elliptic.P256())
	nder, _ := ParseDeviceKey(npub)
	next := ApprovalDevice{ID: NewDeviceID(), Tenant: "tenant-9", Subject: "human-1", Name: "new phone", Platform: "ios", PublicKey: nder, HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: r.now}
	if err := r.devices.Insert(r.ctx, next); err != nil {
		t.Fatal(err)
	}
	in, _ := NewDevSessionToken()
	if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-next", Subject: "human-1", Tenant: "tenant-9", TokenHash: in.Hash, CreatedAt: r.now,
		ExpiresAt: r.now.Add(time.Hour), DeviceID: next.ID, ApprovalMode: ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	if got, _ = r.serve(http.MethodGet, "/v1/me", tok.Plaintext); got.ApprovalMode != ApprovalModePhone || got.ApprovesThrough != next.ID || !got.ViewOnly() || got.PhoneAway {
		t.Errorf("with a new phone: %q %q", got.ApprovalMode, got.ApprovesThrough)
	}
}
