package handlers_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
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

// Invariant: planque closes a computer's ask for a Coach connection's
// approval only through KIFF's device verify, with the request's fields, never
// a message: KIFF rebuilds planque's message from them, with planque's host as
// KIFF keeps it for the ask, and closes the ask only when the phone's approval
// key signed exactly the request asked.
// Category: authority
// Attack: planque, or anyone with its connector key, closes an ask with a message of its choosing, a path or body other than the one asked, or the device key alone
// Refused: the ask stays open (changed), or 400 for a message beside an ask
func TestPlanqueClosesAConnectionsAskThroughDeviceVerifyByTheRequestsFields(t *testing.T) {
	ctx := context.Background()
	members := membership.NewMemoryStore()
	svc := membership.NewService(members)
	if _, err := svc.EnsureFounder(ctx, "t1", "alice"); err != nil {
		t.Fatal(err)
	}
	devices := auth.NewMemoryDeviceStore()
	deviceKey, deviceDER := p256(t)
	approvalKey, approvalDER := p256(t)
	phone := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: "t1", Subject: "alice", Name: "phone", Platform: "ios", PublicKey: deviceDER, CreatedAt: time.Now()}
	if err := devices.Insert(ctx, phone); err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewMemoryDeveloperSessionStore()
	now := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
	if err := sessions.Insert(ctx, auth.DeveloperSession{ID: "sess-1", Subject: "alice", Tenant: "t1", TokenHash: sha256.Sum256([]byte("tok")), CreatedAt: now,
		ExpiresAt: now.Add(time.Hour), DevicePublicKey: deviceDER, DeviceID: phone.ID, ApprovalPublicKey: approvalDER}); err != nil {
		t.Fatal(err)
	}
	// The asking computer, with an approval key of its own (a passkey-less Mac would have none; this one has one so the
	// row reads the ask's phone, not the key's kind).
	macKey, macDER := p256(t)
	macApproval, macApprovalDER := p256(t)
	_ = macKey
	mac := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: "t1", Subject: "alice", Name: "mac", Platform: "macos", PublicKey: macDER, CreatedAt: time.Now()}
	if err := devices.Insert(ctx, mac); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Insert(ctx, auth.DeveloperSession{ID: "sess-mac", Subject: "alice", Tenant: "t1", TokenHash: sha256.Sum256([]byte("tok-mac")), CreatedAt: now,
		ExpiresAt: now.Add(time.Hour), DevicePublicKey: macDER, DeviceID: mac.ID, ApprovalPublicKey: macApprovalDER}); err != nil {
		t.Fatal(err)
	}
	store := asks.NewMemoryStore()
	path := "/v1/accounts/t1/grants/grt_AbCdEfGh12345678/approve"
	body := `{"digest":"` + strings.Repeat("0a", 32) + `"}`
	open := func(id string) {
		t.Helper()
		if err := store.Open(ctx, asks.Ask{ID: id, Tenant: "t1", Subject: "alice", Computer: "dev_mac_" + id, Phone: phone.ID, Service: asks.ServicePlanque,
			Method: http.MethodPost, Host: "planque.kiff.test", Path: path, Body: []byte(body), BodySHA256: asks.BodySHA256([]byte(body)),
			CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	h := handlers.NewDeviceVerifyHandler(devices, svc).WithSessions(sessions).WithAsks(store)
	handlers.SetClock(h, func() time.Time { return now.Add(time.Minute) })
	h.Register(mux)
	connector := auth.Identity{Tenant: "t1", Subject: "alice", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}}
	signedAt := "2026-12-18T14:01:00Z"
	planqueMessage := func(host, method, uri, bodySHA string) string {
		return strings.Join([]string{"planque.request.v1", "https://" + host, "t1", method, uri, bodySHA, signedAt}, "\n")
	}
	sign := func(key *ecdsa.PrivateKey, msg string) string {
		digest := sha256.Sum256([]byte(msg))
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		return base64.StdEncoding.EncodeToString(sig)
	}
	verify := func(req map[string]string) (int, map[string]any) {
		if req["device_id"] == "" {
			req["device_id"] = phone.ID
		}
		req["capability"] = "tools.connect"
		sent := map[string]any{}
		for k, v := range req {
			sent[k] = v
		}
		if req["says"] != "" {
			sent["says"] = true
		}
		b, _ := json.Marshal(sent)
		rec := httptest.NewRecorder()
		withFakeIdentity(mux, connector).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/devices/verify", bytes.NewReader(b)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	fields := func(ask, sig, method, uri, bodySHA string) map[string]string {
		return map[string]string{"ask": ask, "signature": sig, "method": method, "uri": uri, "body_sha256": bodySHA, "signed_at": signedAt}
	}
	bodySHA := asks.BodySHA256([]byte(body))
	signedRight := sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, path, bodySHA))

	// A message beside an ask: KIFF never takes the bytes from planque here.
	open("a1")
	req := fields("a1", signedRight, http.MethodPost, path, bodySHA)
	req["message"] = base64.StdEncoding.EncodeToString([]byte(planqueMessage("planque.kiff.test", http.MethodPost, path, bodySHA)))
	if code, out := verify(req); code != http.StatusBadRequest {
		t.Errorf("a message beside an ask: %d %v", code, out)
	}
	// Signed over another host (the host isn't the request's to say): the signature fails.
	if _, out := verify(fields("a1", sign(approvalKey, planqueMessage("evil.test", http.MethodPost, path, bodySHA)), http.MethodPost, path, bodySHA)); out["valid"] != false {
		t.Errorf("signed for another host: %v", out)
	}
	// Another route of planque's, or another body: never closes the ask.
	other := "/v1/accounts/t1/grants/grt_AbCdEfGh12345678/sites/approve"
	if _, out := verify(fields("a1", sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, other, bodySHA)), http.MethodPost, other, bodySHA)); out["ask"] == asks.ClosedDone {
		t.Errorf("another route closed the ask: %v", out)
	}
	otherBody := asks.BodySHA256([]byte(`{"digest":"` + strings.Repeat("0b", 32) + `"}`))
	// A named ask this request doesn't close fails the verify, so nothing runs under a wrong ask.
	if _, out := verify(fields("a1", sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, path, otherBody)), http.MethodPost, path, otherBody)); out["valid"] != false || out["reason"] != "ask_not_this_request" {
		t.Errorf("another body: %v", out)
	}
	// The device key alone signs nothing a computer asked for.
	if _, out := verify(fields("a1", sign(deviceKey, planqueMessage("planque.kiff.test", http.MethodPost, path, bodySHA)), http.MethodPost, path, bodySHA)); out["valid"] != false || out["reason"] != "ask_not_this_request" {
		t.Errorf("the device key alone: %v", out)
	}
	// A signature from too long ago, or ahead of KIFF's clock: the same window as KIFF's other checks.
	for _, at := range []string{"2026-12-18T13:50:00Z", "2026-12-18T14:10:00Z"} {
		f := fields("a1", signedRight, http.MethodPost, path, bodySHA)
		f["signed_at"] = at
		if _, out := verify(f); out["valid"] != false || out["reason"] != "signed_at_out_of_range" {
			t.Errorf("signed at %s: %v", at, out)
		}
	}
	// The asking computer signs its own ask: never the ask's phone, so it fails.
	byMac := fields("a1", sign(macApproval, planqueMessage("planque.kiff.test", http.MethodPost, path, bodySHA)), http.MethodPost, path, bodySHA)
	byMac["device_id"] = mac.ID
	if _, out := verify(byMac); out["valid"] != false {
		t.Errorf("the computer closed its own ask: %v", out)
	}
	// Another account's ask reads as none.
	if err := store.Open(ctx, asks.Ask{ID: "x1", Tenant: "t2", Subject: "bob", Computer: "dev_bob_mac", Phone: "dev_bob_phone", Service: asks.ServicePlanque,
		Method: http.MethodPost, Host: "planque.kiff.test", Path: "/v1/accounts/t2/grants/grt_AbCdEfGh12345678/approve", Body: []byte(body), BodySHA256: bodySHA,
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
		t.Fatal(err)
	}
	if _, out := verify(fields("x1", signedRight, http.MethodPost, path, bodySHA)); out["valid"] != false || out["reason"] != asks.ClosedNone {
		t.Errorf("another account's ask: %v", out)
	}
	// The phone's approval key over exactly the request asked: the ask closes, and planque, which said that it says what its act
	// came to, has the slip for it.
	slipped := fields("a1", signedRight, http.MethodPost, path, bodySHA)
	slipped["says"] = "yes"
	code, out := verify(slipped)
	if code != http.StatusOK || out["valid"] != true || out["key"] != auth.KeyCritical || out["ask"] != asks.ClosedDone {
		t.Fatalf("the asked request: %d %v", code, out)
	}
	slip, _ := out["slip"].(string)
	if kept, err := (asks.Closer{Store: store}).SlipAsk(ctx, "a1", "t1", "", slip, http.StatusConflict, now.Add(time.Minute)); err != nil || !kept {
		t.Errorf("planque's slip %q: %v %v", slip, kept, err)
	}
	if got, _ := store.Get(ctx, "a1", now.Add(time.Minute)); got.CameToAt(now.Add(time.Minute)) != asks.CameToRefused {
		t.Errorf("what planque's act came to: %+v", got)
	}
	if got, _ := store.Get(ctx, "a1", now.Add(time.Minute)); got.Status != asks.StatusDone {
		t.Errorf("the ask after: %+v", got)
	}
	// Closed once: the same answer again fails.
	if _, out := verify(fields("a1", signedRight, http.MethodPost, path, bodySHA)); out["valid"] != false {
		t.Errorf("a second close: %v", out)
	}
	// One signature closes one ask: a second ask for the same request (planque's approve failed after the close, and the
	// computer asked again) never closes on the phone's first signature, only on a new one.
	open("a3")
	if _, out := verify(fields("a3", signedRight, http.MethodPost, path, bodySHA)); out["valid"] != false || out["reason"] != "signature_replayed" {
		t.Errorf("a second ask on the first signature: %v", out)
	}
	if got, _ := store.Get(ctx, "a3", now.Add(time.Minute)); got.Status != asks.StatusOpen {
		t.Errorf("the second ask after a replayed signature: %+v", got)
	}
	// A cancelled ask: the answer must not act.
	open("a2")
	if _, err := store.Cancel(ctx, "a2", "t1", "dev_mac_a2", now); err != nil {
		t.Fatal(err)
	}
	// The phone answers each ask with its own signature, at its own time.
	later := "2026-12-18T14:01:30Z"
	cancelledAnswer := fields("a2", sign(approvalKey, strings.Replace(planqueMessage("planque.kiff.test", http.MethodPost, path, bodySHA), signedAt, later, 1)), http.MethodPost, path, bodySHA)
	cancelledAnswer["signed_at"] = later
	if _, out := verify(cancelledAnswer); out["valid"] != false || out["reason"] != "ask_cancelled" {
		t.Errorf("a cancelled ask: %v", out)
	}
	// An ask that isn't planque's is never closed here.
	if err := store.Open(ctx, asks.Ask{ID: "k1", Tenant: "t1", Subject: "alice", Computer: "dev_mac_k1", Phone: phone.ID, Service: asks.ServiceKIFF,
		Method: http.MethodPost, Host: "api.kiff.test", Path: "/v1/me/mandates", Body: []byte(`{}`), BodySHA256: asks.BodySHA256([]byte(`{}`)),
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
		t.Fatal(err)
	}
	// Its message is never built over another service's host: the verify fails before any signature is checked.
	if code, out := verify(fields("k1", signedRight, http.MethodPost, path, bodySHA)); code != http.StatusOK || out["valid"] != false || out["reason"] != "not_a_planque_ask" {
		t.Errorf("a KIFF ask through verify: %d %v", code, out)
	}
	// Fields of the wrong shape.
	for name, f := range map[string]map[string]string{
		"a query":           fields("a1", signedRight, http.MethodPost, path+"?x=1", bodySHA),
		"a ..":              fields("a1", signedRight, http.MethodPost, "/v1/accounts/t1/grants/grt_x/../grt_AbCdEfGh12345678/approve", bodySHA),
		"an encoded slash":  fields("a1", signedRight, http.MethodPost, "/v1/accounts/t1/grants/grt_AbCdEfGh1234%2F678/approve", bodySHA),
		"upper-case hex":    fields("a1", signedRight, http.MethodPost, path, strings.ToUpper(bodySHA)),
		"a GET":             fields("a1", signedRight, http.MethodGet, path, bodySHA),
		"a body hash":       fields("a1", signedRight, http.MethodPost, path, "nothex"),
		"no signed_at":      {"ask": "a1", "signature": signedRight, "method": http.MethodPost, "uri": path, "body_sha256": bodySHA},
		"a line in a field": fields("a1", signedRight, http.MethodPost, path+"\nx", bodySHA),
	} {
		if code, out := verify(f); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// A grant with a profile: the ask carries the profile's digest alone, and the phone signs planque's whole approve,
	// with the profile's words in its own language. planque sends that body itself, and KIFF matches it to the ask by its
	// two digests before it checks the signature over the body's own hash.
	pd, wd := strings.Repeat("0c", 32), strings.Repeat("0d", 32)
	asked := `{"digest":"` + strings.Repeat("0a", 32) + `","kiff_profile":{"profile_sha256":"` + pd + `"}}`
	if err := store.Open(ctx, asks.Ask{ID: "p1", Tenant: "t1", Subject: "alice", Computer: "dev_mac_p1", Phone: phone.ID, Service: asks.ServicePlanque,
		Method: http.MethodPost, Host: "planque.kiff.test", Path: path, Body: []byte(asked), BodySHA256: asks.BodySHA256([]byte(asked)),
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
		t.Fatal(err)
	}
	signedBody := `{"digest":"` + strings.Repeat("0a", 32) + `","kiff_profile":{"profile_sha256":"` + pd + `","words_lang":"de","words_sha256":"` + wd + `"}}`
	withBody := func(b string, key *ecdsa.PrivateKey) map[string]string {
		f := fields("p1", sign(key, planqueMessage("planque.kiff.test", http.MethodPost, path, asks.BodySHA256([]byte(b)))), http.MethodPost, path, "")
		delete(f, "body_sha256")
		f["body"] = base64.StdEncoding.EncodeToString([]byte(b))
		return f
	}
	// Another profile's words, or a body with no words: not this ask's.
	for _, b := range []string{
		`{"digest":"` + strings.Repeat("0a", 32) + `","kiff_profile":{"profile_sha256":"` + strings.Repeat("0e", 32) + `","words_sha256":"` + wd + `"}}`,
		`{"digest":"` + strings.Repeat("0b", 32) + `","kiff_profile":{"profile_sha256":"` + pd + `","words_sha256":"` + wd + `"}}`,
		asked,
	} {
		if _, out := verify(withBody(b, approvalKey)); out["valid"] != false || out["reason"] != "ask_not_this_request" {
			t.Errorf("signed %s: %v", b, out)
		}
	}
	// The signed body's hash alone can't close it: the ask's bytes aren't the body signed.
	if _, out := verify(fields("p1", sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, path, asks.BodySHA256([]byte(signedBody)))), http.MethodPost, path, asks.BodySHA256([]byte(signedBody)))); out["valid"] != false || out["reason"] != "ask_not_this_request" {
		t.Errorf("the signed body's hash alone: %v", out)
	}
	// The yes over the account a new sign-in landed on closes on its own route, by the account's hash: never by the yes that
	// started the sign-in, nor by one over another account.
	landedPath, freshPath := strings.Replace(path, "/approve", "/connect-landed", 1), strings.Replace(path, "/approve", "/connect-fresh", 1)
	landed := func(name, h string) string {
		return `{"digest":"` + strings.Repeat("0a", 32) + `","` + name + `":"` + h + `"}`
	}
	named := landed("landed_sha256", pd)
	if err := store.Open(ctx, asks.Ask{ID: "l1", Tenant: "t1", Subject: "alice", Computer: "dev_mac_l1", Phone: phone.ID, Service: asks.ServicePlanque,
		Method: http.MethodPost, Host: "planque.kiff.test", Path: landedPath, Body: []byte(named), BodySHA256: asks.BodySHA256([]byte(named)),
		CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
		t.Fatal(err)
	}
	signs := func(uri, b string) map[string]string {
		f := fields("l1", sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, uri, asks.BodySHA256([]byte(b)))), http.MethodPost, uri, "")
		delete(f, "body_sha256")
		f["body"] = base64.StdEncoding.EncodeToString([]byte(b))
		return f
	}
	for name, f := range map[string]map[string]string{"another account": signs(landedPath, landed("landed_sha256", wd)), "the list's hash": signs(landedPath, landed("with_sha256", pd)),
		"the yes that started it": signs(freshPath, landed("with_sha256", pd))} {
		if _, out := verify(f); out["valid"] != false || out["reason"] != "ask_not_this_request" {
			t.Errorf("landed, %s: %v", name, out)
		}
	}
	if _, out := verify(signs(landedPath, named)); out["valid"] != true || out["ask"] != asks.ClosedDone {
		t.Errorf("the account it landed on: %v", out)
	}
	// A body and a hash together, or a body that isn't base64: the request's shape is refused.
	both := withBody(signedBody, approvalKey)
	both["body_sha256"] = asks.BodySHA256([]byte(signedBody))
	notBase64 := withBody(signedBody, approvalKey)
	notBase64["body"] = "not base64!"
	for name, f := range map[string]map[string]string{"a body and a hash": both, "a body not in base64": notBase64} {
		if code, out := verify(f); code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// A signature over another body, sent beside the right one: the signature fails over the right body's hash.
	wrongSig := withBody(signedBody, approvalKey)
	wrongSig["signature"] = sign(approvalKey, planqueMessage("planque.kiff.test", http.MethodPost, path, asks.BodySHA256([]byte(strings.Replace(signedBody, wd, strings.Repeat("0f", 32), 1)))))
	if _, out := verify(wrongSig); out["valid"] != false {
		t.Errorf("a signature over another body: %v", out)
	}
	// A body past 4 KiB is no approve: refused before anything is read.
	big := withBody(signedBody, approvalKey)
	big["body"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte(" "), 5<<10))
	if code, out := verify(big); code != http.StatusBadRequest {
		t.Errorf("a 5 KiB body: %d %v", code, out)
	}
	// A KIFF ask is never closed by a body: the fields close is planque's alone.
	kiffBody := withBody(signedBody, approvalKey)
	kiffBody["ask"] = "k1"
	if _, out := verify(kiffBody); out["valid"] != false || out["reason"] != "not_a_planque_ask" {
		t.Errorf("a KIFF ask closed with a body: %v", out)
	}
	// The device key alone over the right body: never a close.
	if _, out := verify(withBody(signedBody, deviceKey)); out["valid"] != false {
		t.Errorf("the device key alone over a profile's approve: %v", out)
	}
	// The phone's approval key over the whole approve, the words its own: the ask closes.
	if code, out := verify(withBody(signedBody, approvalKey)); code != http.StatusOK || out["valid"] != true || out["ask"] != asks.ClosedDone {
		t.Fatalf("a profile grant's approve: %d %v", code, out)
	}
	if got, _ := store.Get(ctx, "p1", now.Add(time.Minute)); got.Status != asks.StatusDone {
		t.Errorf("the profile ask after: %+v", got)
	}

}
