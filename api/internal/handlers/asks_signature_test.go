package handlers_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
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
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
)

// Add this Mac (design/add-this-mac.md): tafs cloud asks whether the phone
// signed a request and names the ask it answers. Only the phone's approval
// key over exactly the request asked closes it as done; the device key answers
// changed and leaves it open, and another body is refused; the computer's own
// request is view only; an ask that isn't this phone's is no_such_ask.
func TestThePhonesApprovalOfTheAskedRequestClosesTheAsk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := asks.NewMemoryStore()
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithAsks(asks.Closer{Store: store}).Register(mux)
	policed := auth.DefaultRoutePolicy().Wrap(mux)
	deviceKey, deviceDER := p256(t)
	approvalKey, approvalDER := p256(t)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER, ApprovalMode: auth.ApprovalModeKey}
	const path = "/v1/tafs/taf_1/versions/3/live"
	body := []byte(`{"version":3}`)
	now := time.Now().UTC()
	open := func(id string) {
		t.Helper()
		a := asks.Ask{ID: id, Tenant: "tenant-1", Subject: "user-abc", Computer: "dev_mac", ComputerName: "Ana's Mac", Phone: "dev_phone",
			Service: asks.ServiceTafs, Method: http.MethodPost, Host: "tafs.kiff.test", Path: path, Body: body, BodySHA256: asks.BodySHA256(body),
			CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}
		if err := store.Open(ctx, a, now); err != nil {
			t.Fatal(err)
		}
	}
	at := now
	sign := func(key *ecdsa.PrivateKey, b []byte) string {
		at = at.Add(time.Second)
		ts := at.Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, b, ts))
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig)
	}
	checkAs := func(who auth.Identity, key *ecdsa.PrivateKey, b []byte, ask string) (int, map[string]any) {
		t.Helper()
		req, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256(b), "signature": sign(key, b), "ask": ask})
		rec := httptest.NewRecorder()
		withFakeIdentity(policed, who).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/device-signature", bytes.NewReader(req)))
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	check := func(key *ecdsa.PrivateKey, b []byte, ask string) map[string]any {
		t.Helper()
		code, out := checkAs(phone, key, b, ask)
		if code != http.StatusOK {
			t.Fatalf("the check: %d %v", code, out)
		}
		return out
	}
	status := func(id string) string {
		a, err := store.Get(ctx, id, now)
		if err != nil {
			t.Fatal(err)
		}
		return a.Status
	}

	open("ask_1")
	// The computer itself, in phone mode, sending the same request signed by
	// its own device key and naming the ask: refused as view only before
	// anything is checked, and the ask stays open.
	computerKey, computerDER := p256(t)
	computer := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: computerDER, DeviceSessionID: "sess-mac", DeviceID: "dev_mac", ApprovalMode: auth.ApprovalModePhone, ApprovesThrough: "dev_phone"}
	if code, out := checkAs(computer, computerKey, body, "ask_1"); code != http.StatusForbidden || out["error"] != "view_only" || status("ask_1") != asks.StatusOpen {
		t.Errorf("the computer's own request: %d %v, ask %s", code, out, status("ask_1"))
	}
	if out := check(deviceKey, body, "ask_1"); out["ask"] != asks.ClosedChanged || status("ask_1") != asks.StatusOpen {
		t.Errorf("the device key: %v, ask %s", out["ask"], status("ask_1"))
	}
	if code, out := checkAs(phone, approvalKey, []byte(`{"version":4}`), "ask_1"); code != http.StatusConflict || out["error"] != "ask_other_request" || out["grant"] != nil || status("ask_1") != asks.StatusOpen {
		t.Errorf("another body: %d %v, ask %s", code, out, status("ask_1"))
	}
	if out := check(approvalKey, body, "ask_nope"); out["ask"] != asks.ClosedNone || status("ask_1") != asks.StatusOpen {
		t.Errorf("another ask: %v, ask %s", out["ask"], status("ask_1"))
	}
	if out := check(approvalKey, body, "ask_1"); out["ask"] != asks.ClosedDone || out["key"] != auth.KeyCritical || status("ask_1") != asks.StatusDone {
		t.Errorf("the asked request: %v, ask %s", out, status("ask_1"))
	}
	// No ask named: the answer is as before.
	if out := check(approvalKey, body, ""); out["ask"] != nil {
		t.Errorf("no ask named: %v", out["ask"])
	}
}

// tafs cloud's routes check the phone's signature here, naming the ask: an
// ask its computer cancelled is refused, so tafs cloud acts on nothing, even
// when the phone signed before the cancel and its check lands after it.
func TestTheCheckOfAnAnswerToACancelledAskIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := asks.NewMemoryStore()
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithAsks(asks.Closer{Store: store}).Register(mux)
	policed := auth.DefaultRoutePolicy().Wrap(mux)
	_, deviceDER := p256(t)
	approvalKey, approvalDER := p256(t)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER, ApprovalMode: auth.ApprovalModeKey}
	const path = "/v1/tafs/taf_1/versions/3/live"
	body := []byte(`{"version":3}`)
	now := time.Now().UTC()
	a := asks.Ask{ID: "ask_c", Tenant: "tenant-1", Subject: "user-abc", Computer: "dev_mac", Phone: "dev_phone",
		Service: asks.ServiceTafs, Method: http.MethodPost, Host: "tafs.kiff.test", Path: path, Body: body, BodySHA256: asks.BodySHA256(body),
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}
	if err := store.Open(ctx, a, now); err != nil {
		t.Fatal(err)
	}
	ts := now.Add(time.Second).Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, body, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, approvalKey, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	// The phone signed; then its computer cancelled.
	if _, err := store.Cancel(ctx, "ask_c", "tenant-1", "dev_mac", now); err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256(body),
		"signature": "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig), "ask": "ask_c"})
	rec := httptest.NewRecorder()
	withFakeIdentity(policed, phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/device-signature", bytes.NewReader(req)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ask_cancelled") {
		t.Errorf("the check after a cancel: %d %s; want 409 ask_cancelled", rec.Code, rec.Body.String())
	}
}

// cancelAfterFirstRead is an asks store whose computer cancels right after
// the first read of the ask.
type cancelAfterFirstRead struct {
	*asks.MemoryStore
	reads int
}

func (s *cancelAfterFirstRead) Get(ctx context.Context, id string, now time.Time) (asks.Ask, error) {
	a, err := s.MemoryStore.Get(ctx, id, now)
	s.reads++
	if s.reads == 1 && err == nil {
		_, _ = s.MemoryStore.Cancel(ctx, id, a.Tenant, a.Computer, now)
	}
	return a, err
}

// A cancel that lands while tafs cloud's check of the phone's answer is
// running, after the check read the ask, still stops it: no grant, so tafs
// cloud acts on nothing.
func TestACancelDuringTheCheckOfAnAnswerGrantsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := &cancelAfterFirstRead{MemoryStore: asks.NewMemoryStore()}
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithAsks(asks.Closer{Store: store}).Register(mux)
	policed := auth.DefaultRoutePolicy().Wrap(mux)
	_, deviceDER := p256(t)
	approvalKey, approvalDER := p256(t)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER, ApprovalMode: auth.ApprovalModeKey}
	const path = "/v1/tafs/taf_1/versions/3/live"
	body := []byte(`{"version":3}`)
	now := time.Now().UTC()
	a := asks.Ask{ID: "ask_r", Tenant: "tenant-1", Subject: "user-abc", Computer: "dev_mac", Phone: "dev_phone",
		Service: asks.ServiceTafs, Method: http.MethodPost, Host: "tafs.kiff.test", Path: path, Body: body, BodySHA256: asks.BodySHA256(body),
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}
	if err := store.Open(ctx, a, now); err != nil {
		t.Fatal(err)
	}
	ts := now.Add(time.Second).Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, body, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, approvalKey, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256(body),
		"signature": "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig), "ask": "ask_r"})
	rec := httptest.NewRecorder()
	withFakeIdentity(policed, phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/device-signature", bytes.NewReader(req)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ask_cancelled") || strings.Contains(rec.Body.String(), "grant") {
		t.Errorf("a cancel during the check: %d %s; want 409 ask_cancelled and no grant", rec.Code, rec.Body.String())
	}
}

// Coach's tools step (the batch at KIFF's gateway): the gateway checks the
// phone's signature here, naming the ask, and the ask closes as the
// gateway's. An ask kept under another service for the same request stays
// open: a check closes asks only under the service its route belongs to.
func TestTheGatewaysCheckClosesABatchAskAsTheGateways(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := asks.NewMemoryStore()
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithAsks(asks.Closer{Store: store}).Register(mux)
	policed := auth.DefaultRoutePolicy().Wrap(mux)
	_, deviceDER := p256(t)
	approvalKey, approvalDER := p256(t)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER, ApprovalMode: auth.ApprovalModeKey}
	const path = "/v1/connections/batch"
	body := []byte(`{"connections":[{"name":"coach_read","control":true}]}`)
	now := time.Now().UTC()
	open := func(id, service string) {
		t.Helper()
		a := asks.Ask{ID: id, Tenant: "tenant-1", Subject: "user-abc", Computer: "dev_pc", ComputerName: "Ana's PC", Phone: "dev_phone",
			Service: service, Method: http.MethodPost, Host: "mcp.kiff.test", Path: path, Body: body, BodySHA256: asks.BodySHA256(body),
			CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}
		if err := store.Open(ctx, a, now); err != nil {
			t.Fatal(err)
		}
	}
	at := now
	check := func(ask string, want int) map[string]any {
		t.Helper()
		at = at.Add(time.Second)
		ts := at.Format(time.RFC3339)
		digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, body, ts))
		sig, err := ecdsa.SignASN1(rand.Reader, approvalKey, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		req, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256(body),
			"signature": "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig), "ask": ask})
		rec := httptest.NewRecorder()
		withFakeIdentity(policed, phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/device-signature", bytes.NewReader(req)))
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != want {
			t.Fatalf("the check: %d %v", rec.Code, out)
		}
		return out
	}
	status := func(id string) string {
		a, err := store.Get(ctx, id, now)
		if err != nil {
			t.Fatal(err)
		}
		return a.Status
	}
	open("ask_tafs", asks.ServiceTafs)
	if out := check("ask_tafs", http.StatusConflict); out["ask"] != asks.ClosedOther || status("ask_tafs") != asks.StatusOpen {
		t.Errorf("an ask kept as tafs cloud's: %v, ask %s", out["ask"], status("ask_tafs"))
	}
	if _, err := store.Cancel(ctx, "ask_tafs", "tenant-1", "dev_pc", now); err != nil {
		t.Fatal(err)
	}
	open("ask_gw", asks.ServiceGateway)
	if out := check("ask_gw", http.StatusOK); out["ask"] != asks.ClosedDone || status("ask_gw") != asks.StatusDone {
		t.Errorf("the batch asked of the gateway: %v, ask %s", out["ask"], status("ask_gw"))
	}
}

// unreadCloser is a closer whose store fails as it closes.
type unreadCloser struct{ asks.Closer }

func (unreadCloser) AnswerAsk(context.Context, string, string, string, string, string, string, string, []byte, time.Time) (string, error) {
	return "", errors.New("down")
}

// Invariant: a service gets no grant for a request whose ask can't be read.
// Category: authority
// Attack: the store fails for a moment, and another request is granted under an open ask's name
// Refused: 503 signature_check_unavailable, with no grant
func TestACheckWhoseAskCantBeReadGrantsNothing(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithAsks(unreadCloser{asks.Closer{Store: asks.NewMemoryStore()}}).Register(mux)
	key, der := p256(t)
	_, deviceDER := p256(t)
	phone := auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: der, ApprovalMode: auth.ApprovalModeKey}
	const path = "/v1/tafs/taf_1/versions/3/live"
	body, ts := []byte(`{"version":3}`), time.Now().UTC().Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, body, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256(body),
		"signature": "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig), "ask": "ask_1"})
	rec := httptest.NewRecorder()
	withFakeIdentity(auth.DefaultRoutePolicy().Wrap(mux), phone).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/me/device-signature", bytes.NewReader(req)))
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "grant") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
