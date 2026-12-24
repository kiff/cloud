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
	h := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(r.store), WithDeviceClock(func() time.Time { return r.now })).WithAsksOfThis(r.asksHandler().AsksOfThis)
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
	h2 := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(unreadablePause{r.store}), WithDeviceClock(func() time.Time { return r.now })).WithAsksOfThis(r.asksHandler().AsksOfThis)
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

// Invariant: a computer's pause goes on its row only for the phone it asks (AsksHandler.AsksOfThis), and for nobody when that
// can't be read
// Category: approval
// Attack: another of the person's phones, another person's or another account's reads and offers a pause it can't lift
func TestAComputersAskPauseIsReadOnlyByThePhoneItAsks(t *testing.T) {
	r := newAskRig(t)
	h := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(r.store)).WithAsksOfThis(r.asksHandler().AsksOfThis)
	m, err := r.devices.Get(context.Background(), askMac)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		caller func(*auth.Identity)
		told   bool
	}{
		"the phone that paired it": {func(*auth.Identity) {}, true},
		"another phone of theirs":  {func(id *auth.Identity) { id.DeviceID = "dev_phone2" }, false},
		"another person":           {func(id *auth.Identity) { id.Subject = "u_bo" }, false},
		"another account":          {func(id *auth.Identity) { id.Tenant = "acct_other" }, false},
		"the computer itself":      {func(id *auth.Identity) { id.DeviceID = askMac }, false},
	} {
		id, row := phone(), map[string]any{}
		c.caller(&id)
		h.withAskPaused(context.Background(), row, id, m, r.now)
		if _, told := row["ask_paused"]; told != c.told {
			t.Errorf("%s: told %v, want %v", name, told, c.told)
		}
	}
}
