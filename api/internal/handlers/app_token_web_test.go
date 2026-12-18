package handlers_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/appsignin"
	"github.com/kiff/cloud/api/internal/auth"
)

// codeTo signs Ana in inside the sheet with redirect as the way back, and
// returns the code it gets.
func (r *appRig) codeTo(t *testing.T, redirect string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(appVerifier))
	q := url.Values{"response_type": {"code"}, "client_id": {appsignin.ClientID}, "redirect_uri": {redirect},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "state": {"state-0123456789abcdef"}}
	w := httptest.NewRecorder()
	r.app.Authorize(w, httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil))
	loc, _ := url.Parse(w.Header().Get("Location"))
	req := httptest.NewRequest("POST", "/v1/auth/app/approve", strings.NewReader(`{"request":"`+loc.Query().Get("request")+`"}`))
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{Subject: "user_ana", Tenant: "t_ana", Method: auth.MethodSession}))
	aw := httptest.NewRecorder()
	r.appMux.ServeHTTP(aw, req)
	var out struct {
		RedirectTo string `json:"redirect_to"`
	}
	_ = json.Unmarshal(aw.Body.Bytes(), &out)
	back, _ := url.Parse(out.RedirectTo)
	if back == nil || back.Query().Get("code") == "" || !strings.HasPrefix(out.RedirectTo, redirect+"?") {
		t.Fatalf("no code back to %s: %d %s", redirect, aw.Code, aw.Body.String())
	}
	return back.Query().Get("code")
}

func webBody(code, key string, over map[string]any) map[string]any {
	b := appBody(code, map[string]any{"redirect_uri": appsignin.WebRedirectURI, "public_key": key, "platform": auth.WebPlatform,
		"approval": "passkey", "key_store": auth.KeyStoreSoftware, "device_name": "Chrome · Android"})
	for k, v := range over {
		if v == nil {
			delete(b, k)
		} else {
			b[k] = v
		}
	}
	return b
}

// tafs on the web signs in through its own page, as the account's first
// device, and is view-only: its key is in software, it has no approval key,
// and its kind is other whatever its name says.
func TestTheWebSignsInViewOnlyEvenAsTheFirstDevice(t *testing.T) {
	r := newAppRig(t, true)
	der, key := newKey(t)
	status, out := r.token(t, webBody(r.codeTo(t, appsignin.WebRedirectURI), key, nil))
	if status != http.StatusOK || out["approval_mode"] != auth.ApprovalModeView {
		t.Fatalf("web: %d %v", status, out)
	}
	dev, err := r.devices.FindByKey(context.Background(), "t_ana", "user_ana", der)
	if err != nil || dev.Platform != auth.WebPlatform || dev.HasApprovalKey || dev.Kind != auth.DeviceOther {
		t.Fatalf("device: %+v %v", dev, err)
	}
	parsed, _ := auth.ParseDevSessionToken(out["access_token"].(string))
	sess, err := r.sessions.GetByHash(context.Background(), parsed.Hash, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if id := (auth.Identity{ApprovalMode: sess.ApprovalMode, KeyStore: dev.KeyStore}); sess.ApprovalMode != auth.ApprovalModeView || dev.KeyStore != auth.KeyStoreSoftware || !id.ViewOnly() || id.SoftwareKeyPasskey() {
		t.Fatalf("the web's session must approve nothing: %+v", sess)
	}
}

// KIFF holds the web to view, never the page: an approval key, a key store
// left out, or no passkey line is refused, before the code is spent.
func TestTheWebCantSendWhatWouldApprove(t *testing.T) {
	r := newAppRig(t, true)
	_, key := newKey(t)
	_, appr := newKey(t)
	c := r.codeTo(t, appsignin.WebRedirectURI)
	for name, over := range map[string]map[string]any{
		"an approval key":     {"approval_public_key": appr, "approval": nil, "key_store": nil},
		"no key store":        {"key_store": nil},
		"no passkey line":     {"approval": nil, "key_store": nil},
		"no device key":       {"public_key": nil, "approval": nil, "key_store": nil},
		"an approval key too": {"approval_public_key": appr},
	} {
		if status, out := r.token(t, webBody(c, key, over)); status != http.StatusBadRequest || out["error"] == "invalid_grant" {
			t.Fatalf("%s: %d %v", name, status, out)
		}
	}
	if status, out := r.token(t, webBody(c, key, nil)); status != http.StatusOK || out["approval_mode"] != auth.ApprovalModeView {
		t.Fatalf("the same code, fixed: %d %v", status, out)
	}
}

// The web's way back and the web device are bound both ways.
func TestTheWebsRedirectAndTheWebAreBound(t *testing.T) {
	r := newAppRig(t, true)
	_, key := newKey(t)
	_, appr := newKey(t)
	// The web's way back, a Mac's fields.
	if status, out := r.token(t, appBody(r.codeTo(t, appsignin.WebRedirectURI), map[string]any{"redirect_uri": appsignin.WebRedirectURI,
		"public_key": key, "approval_public_key": appr, "platform": "macos"})); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("web redirect, macos: %d %v", status, out)
	}
	// The apps' way back, the web's fields.
	if status, out := r.token(t, webBody(r.code(t), key, map[string]any{"redirect_uri": appsignin.RedirectURI})); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("app redirect, web: %d %v", status, out)
	}
	// A code minted for one way back never redeems at the other.
	if status, out := r.token(t, webBody(r.code(t), key, nil)); status != http.StatusBadRequest || out["error"] != "invalid_grant" {
		t.Fatalf("app code at the web's redirect: %d %v", status, out)
	}
}

// Only the web's exact address is a way back: no other path, no query, no
// look-alike host. Each is a 400 page, never a redirect.
func TestOnlyTheWebsExactAddressIsAWayBack(t *testing.T) {
	r := newAppRig(t, true)
	for _, bad := range []string{"https://tafs.kiff.dev/x", "https://tafs.kiff.dev", "https://tafs.kiff.dev/?a=1", "https://tafs.kiff.dev.evil/", "http://tafs.kiff.dev/"} {
		q := url.Values{"response_type": {"code"}, "client_id": {appsignin.ClientID}, "redirect_uri": {bad},
			"code_challenge": {strings.Repeat("A", 43)}, "code_challenge_method": {"S256"}, "state": {"state-0123456789abcdef"}}
		w := httptest.NewRecorder()
		r.app.Authorize(w, httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil))
		if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
			t.Fatalf("%s: %d %q", bad, w.Code, w.Header().Get("Location"))
		}
	}
}

// The device flow never takes the web: it signs in through its own page only.
func TestTheDeviceFlowRefusesTheWeb(t *testing.T) {
	r := newAppRig(t, true)
	_, key := newKey(t)
	b, _ := json.Marshal(map[string]any{"public_key": key, "platform": auth.WebPlatform, "approval": "passkey", "key_store": auth.KeyStoreSoftware, "device_name": "Chrome"})
	w := httptest.NewRecorder()
	r.pub.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/auth/device/start", bytes.NewReader(b)))
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusBadRequest || out["error"] != "invalid_platform" {
		t.Fatalf("device start, web: %d %v", w.Code, out)
	}
}

// A refusal at the start goes back to the way back the request named: the
// web hears "no" on its own page, with its state; the apps on theirs.
func TestARefusalGoesBackToTheWayBackThatAsked(t *testing.T) {
	r := newAppRig(t, false)
	for _, back := range []string{appsignin.WebRedirectURI, appsignin.RedirectURI} {
		q := url.Values{"response_type": {"code"}, "client_id": {appsignin.ClientID}, "redirect_uri": {back},
			"code_challenge": {strings.Repeat("A", 43)}, "code_challenge_method": {"S256"}, "state": {"state-0123456789abcdef"}}
		w := httptest.NewRecorder()
		r.app.Authorize(w, httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil))
		loc := w.Header().Get("Location")
		u, _ := url.Parse(loc)
		if w.Code != http.StatusFound || !strings.HasPrefix(loc, back+"?") || u.Query().Get("error") != "unsupported_client" || u.Query().Get("state") != "state-0123456789abcdef" {
			t.Fatalf("%s: %d %q", back, w.Code, loc)
		}
	}
}
