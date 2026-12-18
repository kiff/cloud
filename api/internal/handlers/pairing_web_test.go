package handlers_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
)

// tafs on the web pairs as platform web, kind browser, and only with key_store
// software and no approval key: it approves nothing. Neither value pairs any
// other way, so it can never come in as a device that approves.
func TestABrowserPairsOnlyAsASoftwareKeyedViewDevice(t *testing.T) {
	t.Parallel()
	r := newPairRig(t, handlers.WithDevicePasskeys(auth.NewMemoryPasskeyStore()))
	browser := func() map[string]any {
		q := viewQR(r, "browser")
		q["platform"], q["name"] = auth.WebPlatform, "Chrome on a Mac"
		return q
	}
	for name, spoil := range map[string]func(q map[string]any){
		"in hardware":          func(q map[string]any) { delete(q, "key_store"); q["approval_pub"] = b64url(r.pcApprovalDER) },
		"with an approval key": func(q map[string]any) { q["approval_pub"] = b64url(r.pcApprovalDER) },
		"kind hello":           func(q map[string]any) { q["kind"] = "hello" },
		"kind passkey":         func(q map[string]any) { q["kind"] = "passkey" },
		"kind extension":       func(q map[string]any) { q["kind"] = "extension" },
		"browser on macos":     func(q map[string]any) { q["platform"] = "macos" },
		"browser on chrome":    func(q map[string]any) { q["platform"] = "chrome" },
		"as a phone":           func(q map[string]any) { q["platform"] = "android" },
		"with a device kind":   func(q map[string]any) { q["device_kind"] = "android_phone" },
		"with a credential": func(q map[string]any) {
			q["credential"] = map[string]string{"id": b64url([]byte("cred")), "public_key": b64url(r.pcApprovalDER)}
		},
	} {
		q := browser()
		spoil(q)
		if code, out := r.approve(q); code != http.StatusBadRequest || out["error"] != "invalid_pairing" {
			t.Errorf("%s: %d %v, want 400 invalid_pairing", name, code, out)
		}
	}
	// Web is no kind for another platform either.
	q := viewQR(r, "hello")
	q["platform"] = auth.WebPlatform
	if code, out := r.approve(q); code != http.StatusBadRequest || out["error"] != "invalid_pairing" {
		t.Errorf("web with kind hello: %d %v", code, out)
	}
}

// A browser a phone holding an approval key pairs asks that phone (mode
// phone, bound to it), as an added Mac does, and still approves nothing
// itself. Paired with no such phone, it stays view.
func TestABrowserAPhonePairsAsksThatPhone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pair := func(markPhone bool) (map[string]any, auth.DeveloperSession, *pairRig) {
		t.Helper()
		r := newPairRig(t, handlers.WithDevicePasskeys(auth.NewMemoryPasskeyStore()))
		if markPhone {
			if err := r.devices.MarkApprovalKey(ctx, r.phone.DeviceID); err != nil {
				t.Fatal(err)
			}
		}
		q := viewQR(r, "browser")
		q["platform"], q["name"] = auth.WebPlatform, "Chrome on a Mac"
		if code, out := r.approve(q); code != http.StatusCreated {
			t.Fatalf("the pairing: %d %v", code, out)
		}
		code, out := r.claim(q["nonce"].(string), r.pcDER, r.pcKey)
		if code != http.StatusOK {
			t.Fatalf("the claim: %d %v", code, out)
		}
		parsed, _ := auth.ParseDevSessionToken(out["access_token"].(string))
		sess, err := r.sessions.GetByHash(ctx, parsed.Hash, r.now)
		if err != nil {
			t.Fatal(err)
		}
		return out, sess, r
	}

	out, sess, r := pair(true)
	if out["approval_mode"] != auth.ApprovalModePhone || sess.ApprovalMode != auth.ApprovalModePhone || sess.ApprovesThrough != r.phone.DeviceID ||
		len(sess.ApprovalPublicKey) != 0 {
		t.Fatalf("the browser a phone paired: %v, session %q through %q", out["approval_mode"], sess.ApprovalMode, sess.ApprovesThrough)
	}
	d, err := r.devices.Get(ctx, sess.DeviceID)
	if err != nil || d.HasApprovalKey || d.KeyStore != auth.KeyStoreSoftware || d.Platform != auth.WebPlatform || d.Kind != auth.DeviceOther {
		t.Fatalf("the browser's device: %+v %v", d, err)
	}

	if out, sess, _ := pair(false); out["approval_mode"] != auth.ApprovalModeView || sess.ApprovesThrough != "" {
		t.Fatalf("with no phone that approves: %v through %q", out["approval_mode"], sess.ApprovesThrough)
	}
}
