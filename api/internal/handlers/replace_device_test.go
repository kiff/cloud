package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
)

// "Replace this one" (the owner's yes, 7 Dec): a reinstalled phone's new key enrolled a second approving device of the
// same phone, and old ones piled up. The browser's approval offers the person's own approving phones of the same class
// (a phone for a phone, a tablet for a tablet), keeps them all by default, and removes the one picked only once the new
// sign-in is minted. A pick it didn't offer approves nothing.
func TestAPhoneReplacesTheOnePickedAfterItsSignIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	notices := &fakeNotices{}
	rig, devices := devicesRig(t, "tenant-1", "user-abc", handlers.WithDeviceNotices(fakeEmails{"user-abc": "ana@example.com"}, notices))
	keyed := func(name, platform, kind string) map[string]string {
		_, k := newKey(t)
		_, a := newKey(t)
		return map[string]string{"public_key": k, "approval_public_key": a, "device_name": name, "platform": platform, "kind": kind}
	}
	old := signIn(t, rig, keyed("Pixel", "android", "android_phone"))
	rig.advance(time.Minute)
	tablet := signIn(t, rig, keyed("iPad", "ipados", "ipad"))
	rig.advance(time.Minute)

	start := func(body map[string]string) (deviceCode, userCode string) {
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		rig.pub.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/device/start", bytes.NewReader(b)))
		var out struct {
			DeviceCode string `json:"device_code"`
			UserCode   string `json:"user_code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
		}
		return out.DeviceCode, out.UserCode
	}
	lookup := func(userCode string) map[string]any {
		rec := httptest.NewRecorder()
		rig.authed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/auth/device/pending?user_code="+userCode, nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	approve := func(userCode, replaces string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"user_code": userCode, "replaces": replaces})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/device/approve", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		rig.authed.ServeHTTP(rec, req)
		return rec
	}
	plain := func(s string) string { return strings.NewReplacer("\u2068", "", "\u2069", "").Replace(s) }

	// Never offered: the signing device itself (the old phone's own key, signing in again), nor anything to a sign-in that
	// doesn't enrol an approval key here (a phone with none).
	sameKey := keyed("Pixel", "android", "android_phone")
	rig.advance(time.Minute)
	same := signIn(t, rig, sameKey)
	rig.advance(time.Minute)
	_, again := start(map[string]string{"public_key": sameKey["public_key"], "approval_public_key": sameKey["approval_public_key"], "device_name": "Pixel", "platform": "android", "kind": "android_phone"})
	for _, o := range func() []any { v, _ := lookup(again)["replaceable"].([]any); return v }() {
		if o.(map[string]any)["id"] == same.DeviceID {
			t.Fatalf("the signing device was offered to replace itself: %v", o)
		}
	}
	_, k := newKey(t)
	_, keyless := start(map[string]string{"public_key": k, "device_name": "Galaxy", "platform": "android", "kind": "android_phone"})
	if got := lookup(keyless)["replaceable"]; got != nil {
		t.Fatalf("a sign-in with no approval key was offered %v", got)
	}
	// Those two sign-ins, and the extra Pixel row, aren't what the rest checks: start again from the old phone alone.
	if err := devices.Revoke(ctx, same.DeviceID, rig.now); err != nil && same.DeviceID != old.DeviceID {
		t.Fatal(err)
	}

	// The lookup offers the old phone alone: not the iPad (another class), not the new phone itself.
	deviceCode, userCode := start(keyed("OPPO", "android", "android_phone"))
	got := lookup(userCode)
	offered, _ := got["replaceable"].([]any)
	if len(offered) != 1 || offered[0].(map[string]any)["id"] != old.DeviceID || got["replaceable_class"] != "phone" {
		t.Fatalf("the lookup offered %v (class %v), want the old phone alone", offered, got["replaceable_class"])
	}
	// A pick it didn't offer approves nothing: the iPad, an id not the person's.
	for name, id := range map[string]string{"the iPad": tablet.DeviceID, "an id not theirs": "dev_someone_else"} {
		if rec := approve(userCode, id); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "replace_refused") {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if d, err := devices.Get(ctx, old.DeviceID); err != nil || d.IsRevoked() {
		t.Fatalf("a refused pick touched the old phone: %+v %v", d, err)
	}
	// The old phone picked: approved, then removed, its session ended, and the mail says it was replaced.
	if rec := approve(userCode, old.DeviceID); rec.Code != http.StatusOK {
		t.Fatalf("approve replacing the old phone: %d %s", rec.Code, rec.Body.String())
	}
	rig.advance(6 * time.Second)
	if _, tok := rig.poll(t, deviceCode); tok["access_token"] == nil {
		t.Fatalf("the new phone got no session: %v", tok)
	}
	if d, err := devices.Get(ctx, old.DeviceID); err != nil || !d.IsRevoked() {
		t.Fatalf("the old phone wasn't removed: %+v %v", d, err)
	}
	if _, err := rig.sessions.GetByHash(ctx, old.TokenHash, rig.now); err == nil {
		t.Fatal("the old phone's session still verifies")
	}
	if d, err := devices.Get(ctx, tablet.DeviceID); err != nil || d.IsRevoked() {
		t.Fatalf("the iPad went too: %+v %v", d, err)
	}
	notices.mu.Lock()
	last := notices.sent[len(notices.sent)-1]
	notices.mu.Unlock()
	if plain(last.Subject) != "OPPO replaced Pixel on KIFF" || !strings.Contains(plain(last.Body), "in place of Pixel, which was removed") {
		t.Fatalf("the mail: %q / %q", last.Subject, last.Body)
	}

	// Left at "No, keep them all" (no replaces): approved, nothing removed, and the mail is the new-approver one.
	rig.advance(time.Minute)
	third := signIn(t, rig, keyed("Galaxy", "android", "android_phone"))
	if d, err := devices.Get(ctx, tablet.DeviceID); err != nil || d.IsRevoked() || third.DeviceID == "" {
		t.Fatalf("a sign-in with no pick removed something: %+v %v", d, err)
	}
	notices.mu.Lock()
	last = notices.sent[len(notices.sent)-1]
	notices.mu.Unlock()
	if !strings.Contains(last.Subject, "Galaxy can approve on KIFF now") {
		t.Fatalf("the default's mail: %q", last.Subject)
	}

	// The same phone reinstalled keeps its name: the mail tells the removed one by the day it was added.
	rig.advance(time.Minute)
	deviceCode, userCode = start(keyed("Galaxy", "android", "android_phone"))
	if rec := approve(userCode, third.DeviceID); rec.Code != http.StatusOK {
		t.Fatalf("replacing a phone of the same name: %d %s", rec.Code, rec.Body.String())
	}
	rig.advance(6 * time.Second)
	rig.poll(t, deviceCode)
	notices.mu.Lock()
	last = notices.sent[len(notices.sent)-1]
	notices.mu.Unlock()
	if plain(last.Subject) != "Galaxy replaced Galaxy (added 19 Oct) on KIFF" {
		t.Fatalf("two phones of one name: %q", plain(last.Subject))
	}
}

// failingMint is a device store whose read of "has an approving device" fails when asked to: the mint of a new phone's
// session fails there, after the pick was offered and checked.
type failingMint struct {
	*auth.MemoryDeviceStore
	fail *atomic.Bool
}

func (f failingMint) HasApprovalDevice(ctx context.Context, tenant, subject string, since time.Time) (bool, error) {
	if f.fail.Load() {
		return false, errors.New("store down")
	}
	return f.MemoryDeviceStore.HasApprovalDevice(ctx, tenant, subject, since)
}

// The old phone is removed only once the new one's sign-in is minted: a sign-in that fails after the pick leaves it as
// it was, still approving. A re-link (the same phone, a new key) replaces nothing, and a pick with it approves nothing.
func TestASignInThatFailsAfterThePickLeavesTheOldPhone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fail := &atomic.Bool{}
	devices := auth.NewMemoryDeviceStore()
	rig, _ := devicesRig(t, "tenant-1", "user-abc", handlers.WithDeviceStore(failingMint{devices, fail}))
	keyed := func(name string) map[string]string {
		_, k := newKey(t)
		_, a := newKey(t)
		return map[string]string{"public_key": k, "approval_public_key": a, "device_name": name, "platform": "android", "kind": "android_phone"}
	}
	old := signIn(t, rig, keyed("Pixel"))
	rig.advance(time.Minute)
	b, _ := json.Marshal(keyed("OPPO"))
	rec := httptest.NewRecorder()
	rig.pub.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/device/start", bytes.NewReader(b)))
	var started struct {
		UserCode string `json:"user_code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	fail.Store(true)
	body, _ := json.Marshal(map[string]string{"user_code": started.UserCode, "replaces": old.DeviceID})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/device/approve", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rig.authed.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("the sign-in didn't fail: %s", rec.Body.String())
	}
	if d, err := devices.Get(ctx, old.DeviceID); err != nil || d.IsRevoked() {
		t.Fatalf("a sign-in that failed removed the old phone: %+v %v", d, err)
	}
	if _, err := rig.sessions.GetByHash(ctx, old.TokenHash, rig.now); err != nil {
		t.Fatalf("a sign-in that failed ended the old phone's session: %v", err)
	}
}

// Only an approving phone may be replaced: a phone of the same class that signed in without an approval key holds no
// approval to hand over, so the lookup never offers it, and a pick of it approves nothing.
func TestAPhoneWithoutAnApprovalKeyIsNeverOffered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rig, devices := devicesRig(t, "tenant-1", "user-abc")
	_, k := newKey(t)
	keyless := signIn(t, rig, map[string]string{"public_key": k, "device_name": "Pixel", "platform": "android", "kind": "android_phone"})
	if d, err := devices.Get(ctx, keyless.DeviceID); err != nil || d.HasApprovalKey {
		t.Fatalf("the keyless phone's record: %+v %v", d, err)
	}
	rig.advance(time.Minute)

	_, nk := newKey(t)
	_, na := newKey(t)
	b, _ := json.Marshal(map[string]string{"public_key": nk, "approval_public_key": na, "device_name": "OPPO", "platform": "android", "kind": "android_phone"})
	rec := httptest.NewRecorder()
	rig.pub.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/device/start", bytes.NewReader(b)))
	var started struct {
		UserCode string `json:"user_code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rig.authed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/auth/device/pending?user_code="+started.UserCode, nil))
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got["replaceable"] != nil {
		t.Fatalf("a phone without an approval key was offered: %v", got["replaceable"])
	}
	body, _ := json.Marshal(map[string]string{"user_code": started.UserCode, "replaces": keyless.DeviceID})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/device/approve", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rig.authed.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "replace_refused") {
		t.Fatalf("a pick of the keyless phone: %d %s", rec.Code, rec.Body.String())
	}
	if d, err := devices.Get(ctx, keyless.DeviceID); err != nil || d.IsRevoked() {
		t.Fatalf("a refused pick touched the keyless phone: %+v %v", d, err)
	}
}
