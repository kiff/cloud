package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: the devices read tells the phone a computer asks through whether that computer's asks are paused
// (ask_paused), from the same pause the ask path refuses on, so the phone offers "Let this computer ask again" exactly
// where its lift would be taken; no other device, and no other caller, is told
// Category: approval
// Attack: a phone offers the lift on every computer (it can't tell which is paused), or another device of the person
// learns a computer's pause and offers a lift KIFF refuses as not_its_phone
func TestThePhoneAComputerAsksIsToldItsAsksArePaused(t *testing.T) {
	r := newAskRig(t)
	h := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(r.store), WithDeviceClock(func() time.Time { return r.now }))
	devices := http.NewServeMux()
	h.RegisterAuthenticated(devices)
	read := func(id auth.Identity) map[string]map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/me/devices", nil)
		rec := httptest.NewRecorder()
		devices.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), id)))
		if rec.Code != http.StatusOK {
			t.Fatalf("devices: %d %s", rec.Code, rec.Body)
		}
		var out struct {
			Devices []map[string]any `json:"devices"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		byID := map[string]map[string]any{}
		for _, d := range out.Devices {
			byID[d["id"].(string)] = d
		}
		return byID
	}
	m, p := mac(), phone()
	if got := read(p)[askMac]; got["ask_paused"] != false {
		t.Errorf("before any miss: %v", got)
	}
	if _, ok := read(p)[askPhone]["ask_paused"]; ok {
		t.Error("the phone's own row says ask_paused")
	}
	for i := 0; i < asks.Misses; i++ {
		_, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
		if st, _ := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+out["id"].(string)+"/decline", nil); st != http.StatusOK {
			t.Fatalf("decline %d: %d", i, st)
		}
		r.now = r.now.Add(time.Minute)
	}
	if got := read(p)[askMac]; got["ask_paused"] != true {
		t.Errorf("after three misses: %v", got)
	}
	// Only the phone it asks through is told: the Mac itself and another of the person's devices aren't.
	if _, ok := read(m)[askMac]["ask_paused"]; ok {
		t.Error("the computer is told its own pause")
	}
	other := auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: "dev_phone2", DeviceName: "Ana's other phone", ApprovalMode: auth.ApprovalModeKey}
	if _, ok := read(other)[askMac]["ask_paused"]; ok {
		t.Error("another phone is told the Mac's pause")
	}
	// The lift reads back: the next read says not paused.
	if st, _ := r.do(&p, auth.KeyCritical, "POST", "/v1/me/devices/"+askMac+"/lift-ask-pause", nil); st != http.StatusNoContent {
		t.Fatalf("lift: %d", st)
	}
	if got := read(p)[askMac]; got["ask_paused"] != false {
		t.Errorf("after the lift: %v", got)
	}
	// A pause that can't be read is left off: the phone offers nothing it can't confirm.
	h2 := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(unreadablePause{r.store}), WithDeviceClock(func() time.Time { return r.now }))
	devices = http.NewServeMux()
	h2.RegisterAuthenticated(devices)
	if _, ok := read(p)[askMac]["ask_paused"]; ok {
		t.Error("an unread pause is served")
	}
}

// unreadablePause is an asks store whose pause can't be read.
type unreadablePause struct{ asks.Store }

func (unreadablePause) Paused(context.Context, string, string, time.Time) (bool, error) {
	return false, asks.ErrNotFound
}

// Invariant: ask_paused is put on a computer's row only for the phone one of that computer's own live sessions, in
// the caller's account and in phone mode, approves through; a session of another account, a revoked one, one in
// another mode or one through another device tells the caller nothing
// Category: approval
// Attack: a session left from another account, or a revoked one, makes a device read and offer a pause it can't lift
func TestAComputersAskPauseIsReadOnlyThroughItsOwnLiveSession(t *testing.T) {
	r := newAskRig(t)
	h := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(r.store), WithDeviceClock(func() time.Time { return r.now }))
	caller := auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: askPhone}
	asking := auth.DeveloperSession{ID: "ds_x", Tenant: askTenant, DeviceID: askMac, ApprovalMode: auth.ApprovalModePhone, ApprovesThrough: askPhone}
	revoked := r.now.Add(-time.Minute)
	for name, c := range map[string]struct {
		change func(*auth.DeveloperSession)
		told   bool
	}{
		"its own live session":  {func(*auth.DeveloperSession) {}, true},
		"another account's":     {func(s *auth.DeveloperSession) { s.Tenant = "acct_other" }, false},
		"revoked":               {func(s *auth.DeveloperSession) { s.RevokedAt = &revoked }, false},
		"in key mode":           {func(s *auth.DeveloperSession) { s.ApprovalMode = auth.ApprovalModeKey }, false},
		"through another phone": {func(s *auth.DeveloperSession) { s.ApprovesThrough = "dev_phone2" }, false},
		"through no phone":      {func(s *auth.DeveloperSession) { s.ApprovesThrough = "" }, false},
		"another computer's":    {func(s *auth.DeveloperSession) { s.DeviceID = "dev_other_mac" }, false},
	} {
		s := asking
		c.change(&s)
		row := map[string]any{"id": askMac}
		h.withAskPaused(context.Background(), row, caller, askMac, []auth.DeveloperSession{s}, r.now)
		if _, told := row["ask_paused"]; told != c.told {
			t.Errorf("%s: told %v, want %v", name, told, c.told)
		}
	}
}
