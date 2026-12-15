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
	"net/http"
	"net/http/httptest"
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
	if a, err := store.Get(context.Background(), a5, now); err != nil || a.Status != asks.StatusDone {
		t.Errorf("the ask after its approval: %q (%v)", a.Status, err)
	}
}
