package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// An approve-once ask closes by meaning, not by bytes: the phone's answer is
// its own signature over KIFF's record of the hold, so no body hash could
// match the ask's (it has none). The ask closes done only when the ask's own
// phone approves, with its approval key, the very hold the ask names. Another
// hold, another phone, a refusal or the device key's signature each leave it
// as it was.
func TestAnApproveOnceAskClosesOnlyOnItsPhonesApprovalOfItsHold(t *testing.T) {
	f := newHoldFixture(t)
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	store := asks.NewMemoryStore()
	h := NewMandatesHandler(f.store, nil, WithMandatesMemberships(f.members), WithMandatesAsks(asks.Closer{Store: store}),
		WithMandatesClock(func() time.Time { return now }))
	mux := http.NewServeMux()
	h.Register(mux)

	newPhone := func(id string) (auth.Identity, *ecdsa.PrivateKey, *ecdsa.PrivateKey) {
		dk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		ak, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		dd, _ := x509.MarshalPKIXPublicKey(&dk.PublicKey)
		ad, _ := x509.MarshalPKIXPublicKey(&ak.PublicKey)
		p := person("alice", membership.RoleAdmin)
		p.Method, p.DeviceKey, p.DeviceSessionID, p.ApprovalKey, p.DeviceID = auth.MethodDeveloper, dd, "sess-"+id, ad, id
		return p, dk, ak
	}
	phone, phoneDevice, phoneApproval := newPhone("dev_phone")
	other, _, otherApproval := newPhone("dev_other")
	signedAt := now.Add(-30 * time.Second).Format(time.RFC3339)
	answer := func(key *ecdsa.PrivateKey, id, verb string) map[string]any {
		e, err := f.store.Exception(context.Background(), "t1", id)
		if err != nil {
			t.Fatal(err)
		}
		a := auth.Answer{TenantID: "t1", ExceptionID: id, Answer: verb, AccountingVersion: e.AccountingVersion, SignedAt: signedAt}
		digest := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		return map[string]any{"signature": map[string]string{"signed_at": signedAt, "value": base64.StdEncoding.EncodeToString(sig)}}
	}
	send := func(id auth.Identity, ask, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set(auth.AskHeader, ask)
		req = req.WithContext(auth.WithIdentity(req.Context(), id))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	n := 0
	open := func(hold string) string {
		n++
		a := asks.Ask{ID: asks.NewID(), Tenant: "t1", Subject: "alice", Computer: "dev_mac_" + string(rune('a'+n)), Phone: "dev_phone",
			Service: asks.ServiceKIFF, Method: http.MethodPost, Host: "api.kiff.test", Path: "/v1/me/card-exceptions/" + hold + "/approve-once",
			BodySHA256: asks.BodySHA256(nil), CreatedAt: now.Add(-time.Minute), ExpiresAt: now.Add(4 * time.Minute)}
		if err := store.Open(context.Background(), a, now); err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	still := func(name, ask string) {
		t.Helper()
		a, err := store.Get(context.Background(), ask, now)
		if err != nil || a.Status != asks.StatusOpen {
			t.Errorf("%s: the ask is %q (%v); want it left open", name, a.Status, err)
		}
	}

	// Another hold, approved by the ask's phone.
	h1, h2 := f.hold("agent://a"), f.hold("agent://a")
	a1 := open(h1)
	if rr := send(phone, a1, "/v1/me/card-exceptions/"+h2+"/approve-once", answer(phoneApproval, h2, "approve-once")); rr.Code != http.StatusOK {
		t.Fatalf("approving another hold: %d %s", rr.Code, rr.Body.String())
	} else if got := rr.Header().Get(auth.AskStatusHeader); got == asks.ClosedDone {
		t.Errorf("another hold's approval says %q", got)
	}
	still("another hold", a1)

	// The ask's hold, approved by another phone.
	h3 := f.hold("agent://a")
	a3 := open(h3)
	send(other, a3, "/v1/me/card-exceptions/"+h3+"/approve-once", answer(otherApproval, h3, "approve-once"))
	still("another phone", a3)

	// The ask's hold, refused by its phone.
	h4 := f.hold("agent://a")
	a4 := open(h4)
	send(phone, a4, "/v1/me/card-exceptions/"+h4+"/reject", answer(phoneDevice, h4, "reject"))
	still("a refusal", a4)

	// The ask's hold, signed by the phone's device key: refused, the ask kept.
	h5 := f.hold("agent://a")
	a5 := open(h5)
	if rr := send(phone, a5, "/v1/me/card-exceptions/"+h5+"/approve-once", answer(phoneDevice, h5, "approve-once")); rr.Code != http.StatusForbidden {
		t.Errorf("the device key's approval: %d", rr.Code)
	}
	still("the device key", a5)

	// The ask's hold, approved by its phone's approval key: done.
	rr := send(phone, a5, "/v1/me/card-exceptions/"+h5+"/approve-once", answer(phoneApproval, h5, "approve-once"))
	if rr.Code != http.StatusOK || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedDone {
		t.Fatalf("its phone's approval of its hold: %d %q %s", rr.Code, rr.Header().Get(auth.AskStatusHeader), rr.Body.String())
	}
	if a, err := store.Get(context.Background(), a5, now); err != nil || a.Status != asks.StatusDone || a.CameToAt(now) != asks.CameToTaken {
		t.Errorf("the ask after its approval: %q (%v)", a.Status, err)
	}
}

// takeThenCancel is an asks store whose computer cancels right after the
// phone's answer took the ask: the cancel loses.
type takeThenCancel struct {
	*asks.MemoryStore
	cancelErr error
}

func (s *takeThenCancel) Take(ctx context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (asks.Ask, bool, error) {
	a, took, err := s.MemoryStore.Take(ctx, id, phone, method, path, bodySHA256, now)
	if err == nil {
		_, s.cancelErr = s.MemoryStore.Cancel(ctx, id, a.Tenant, a.Computer, now)
	}
	return a, took, err
}

// The computer's Cancel and the phone's approve-once never both win. A
// cancel that lands first stops the approval before anything is written: the
// hold stays held. An approval that took the ask first goes through, and the
// cancel that follows is refused as not open. An approval that took the ask
// and then failed gives it back, open.
func TestACancelAndAnApproveOnceNeverBothWin(t *testing.T) {
	f := newHoldFixture(t)
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	dk, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ak, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	dd, _ := x509.MarshalPKIXPublicKey(&dk.PublicKey)
	ad, _ := x509.MarshalPKIXPublicKey(&ak.PublicKey)
	phone := person("alice", membership.RoleAdmin)
	phone.Method, phone.DeviceKey, phone.DeviceSessionID, phone.ApprovalKey, phone.DeviceID = auth.MethodDeveloper, dd, "sess-dev_phone", ad, "dev_phone"
	signedAt := now.Add(-30 * time.Second).Format(time.RFC3339)
	rig := func(store asks.Store) *http.ServeMux {
		h := NewMandatesHandler(f.store, nil, WithMandatesMemberships(f.members), WithMandatesAsks(asks.Closer{Store: store}),
			WithMandatesClock(func() time.Time { return now }))
		mux := http.NewServeMux()
		h.Register(mux)
		return mux
	}
	approve := func(mux *http.ServeMux, ask, hold string) *httptest.ResponseRecorder {
		e, err := f.store.Exception(ctx, "t1", hold)
		if err != nil {
			t.Fatal(err)
		}
		a := auth.Answer{TenantID: "t1", ExceptionID: hold, Answer: "approve-once", AccountingVersion: e.AccountingVersion, SignedAt: signedAt}
		digest := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, ak, digest[:])
		b, _ := json.Marshal(map[string]any{"signature": map[string]string{"signed_at": signedAt, "value": base64.StdEncoding.EncodeToString(sig)}})
		req := httptest.NewRequest(http.MethodPost, "/v1/me/card-exceptions/"+hold+"/approve-once", bytes.NewReader(b))
		req.Header.Set(auth.AskHeader, ask)
		req = req.WithContext(auth.WithIdentity(req.Context(), phone))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	open := func(store asks.Store, hold, computer string) asks.Ask {
		a := asks.Ask{ID: asks.NewID(), Tenant: "t1", Subject: "alice", Computer: computer, Phone: "dev_phone",
			Service: asks.ServiceKIFF, Method: http.MethodPost, Host: "api.kiff.test", Path: "/v1/me/card-exceptions/" + hold + "/approve-once",
			BodySHA256: asks.BodySHA256(nil), CreatedAt: now.Add(-time.Minute), ExpiresAt: now.Add(4 * time.Minute)}
		if err := store.Open(ctx, a, now); err != nil {
			t.Fatal(err)
		}
		return a
	}
	held := func(name, hold string) {
		t.Helper()
		if e, err := f.store.Exception(ctx, "t1", hold); err != nil || e.Status != "held" {
			t.Errorf("%s: the hold is %q (%v); want still held", name, e.Status, err)
		}
	}

	// The cancel first: nothing is approved.
	plain := asks.NewMemoryStore()
	h1 := f.hold("agent://a")
	a1 := open(plain, h1, "dev_mac_1")
	if _, err := plain.Cancel(ctx, a1.ID, "t1", "dev_mac_1", now); err != nil {
		t.Fatal(err)
	}
	rr := approve(rig(plain), a1.ID, h1)
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "ask_cancelled") || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedCancelled {
		t.Errorf("an approval after the cancel: %d %q %s; want 409 ask_cancelled", rr.Code, rr.Header().Get(auth.AskStatusHeader), rr.Body.String())
	}
	held("after the cancel", h1)

	// The approval takes the ask first: it goes through, and the cancel is refused.
	racing := &takeThenCancel{MemoryStore: asks.NewMemoryStore()}
	h2 := f.hold("agent://a")
	a2 := open(racing, h2, "dev_mac_2")
	if rr := approve(rig(racing), a2.ID, h2); rr.Code != http.StatusOK || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedDone {
		t.Fatalf("the approval first: %d %q %s", rr.Code, rr.Header().Get(auth.AskStatusHeader), rr.Body.String())
	}
	if !errors.Is(racing.cancelErr, asks.ErrNotOpen) {
		t.Errorf("the cancel after the take: %v; want ErrNotOpen", racing.cancelErr)
	}
	if a, _ := racing.MemoryStore.Get(ctx, a2.ID, now); a.Status != asks.StatusDone {
		t.Errorf("the ask: %q; want done", a.Status)
	}

	// The approval took the ask and failed (the hold was already answered): the ask is open again.
	again := asks.NewMemoryStore()
	h3 := f.hold("agent://a")
	if _, err := f.store.ApproveOnce(ctx, "t1", h3, "bob", now); err != nil {
		t.Fatal(err)
	}
	a3 := open(again, h3, "dev_mac_3")
	if rr := approve(rig(again), a3.ID, h3); rr.Code == http.StatusOK {
		t.Fatalf("approving an answered hold: %d", rr.Code)
	}
	if a, _ := again.Get(ctx, a3.ID, now); a.Status != asks.StatusOpen {
		t.Errorf("the ask after a failed approval: %q; want open", a.Status)
	}
}
