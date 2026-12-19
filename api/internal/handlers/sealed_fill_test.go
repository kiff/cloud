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
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/words"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/purchase"
)

// A sealed fill is named by its arguments: a step of its own with a saved
// key, or v1's "sealed" value shaped as a handle, at any depth. Nothing else
// is one, whatever its keys: another tool's own "saved" argument isn't.
func TestASealedFillIsNamedByItsSavedStepOrHandle(t *testing.T) {
	for args, want := range map[string]bool{
		`{"url":"https://shop.example/","read":"r1","steps":[{"saved":[{"ref":"f1","part":"username"},{"ref":"f2","part":"password"}]}]}`: true,
		`{"steps":[{"click":"c1"},{"saved":[]}]}`:                                                        true, // malformed, still a fill
		`{"saved":[{"ref":"f1","part":"password"}]}`:                                                     false,
		`{"filter":{"steps":[{"saved":[{"ref":"f1","part":"password"}]}]}}`:                              false,
		`{"saved":true,"steps":[{"fill":"f1","value":"lamp"}]}`:                                          false,
		`{"url":"https://shop.example/","read":"r1","steps":[{"fill":"f1","sealed":"sec_a1:password"}]}`: true,
		`{"steps":[{"click":"c1"},{"fill":"f2","sealed":"sec_b:username"}]}`:                             true,
		`{"act":{"kind":"fill","ref":"f1","sealed":"sec_x:password:username"}}`:                          true, // malformed, still a fill
		`{"steps":[{"fill":"f1","value":"lamp"}]}`:                                                       false,
		`{"sealed":true,"document":"contract"}`:                                                          false,
		`{"sealed":"envelope"}`:                                                                          false,
		`{"note":"sec_a1:password"}`:                                                                     false,
		`{}`:                                                                                             false,
	} {
		var v any
		if err := json.Unmarshal([]byte(args), &v); err != nil {
			t.Fatal(err)
		}
		if got := namesSealed(v); got != want {
			t.Errorf("%s: %v, want %v", args, got, want)
		}
	}
}

// testSeal is a seal's shape: 337 bytes, base64url, 450 characters. Its
// bytes spell a word a test can search for.
func testSeal(n int) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte(fmt.Sprintf("SEAL-%d-BYTES-", n)), 30)[:337])
}

// spareBits is seal with its last character's unused low bits set: the same
// bytes to a loose base64url decoder, refused by a strict one.
func spareBits(seal string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	last := strings.IndexByte(alphabet, seal[len(seal)-1])
	return seal[:len(seal)-1] + string(alphabet[last|0x0f])
}

// sealDigest is a seal's seal_sha256: SHA-256 of its decoded bytes, base64url.
func sealDigest(seal string) string {
	raw, _ := base64.RawURLEncoding.DecodeString(seal)
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func testRelease(now time.Time, edit func(map[string]any)) json.RawMessage {
	r := map[string]any{"v": 2, "chrome_id": "chr_1", "op": "p-sealed.2", "origin": "https://shop.example", "read_id": "r1",
		"fields": []any{map[string]any{"field_ref": "f1", "part": "username", "seal_sha256": sealDigest(testSeal(1))},
			map[string]any{"field_ref": "f2", "part": "password", "seal_sha256": sealDigest(testSeal(2))}},
		"nonce": base64.RawURLEncoding.EncodeToString([]byte("sixteen-byte-nonce")), "exp": now.Add(60 * time.Second).UnixMilli(), "sig": "MEUCIQ",
		"seals": []any{testSeal(1), testSeal(2)}}
	if edit != nil {
		edit(r)
	}
	b, _ := json.Marshal(r)
	return b
}

// A release is refused on sight when the extension would refuse it: a missing
// field, an origin that isn't https, a short nonce, an exp past or more than
// 2 minutes ahead, or a field it doesn't take.
func TestAReleaseIsCheckedAsTheExtensionWouldOnSight(t *testing.T) {
	now := time.Date(2026, 11, 23, 13, 0, 0, 0, time.UTC)
	if why := releaseRefusal(testRelease(now, nil), now); why != "" {
		t.Fatalf("a good release: %s", why)
	}
	for name, edit := range map[string]func(map[string]any){
		"v1":        func(r map[string]any) { delete(r, "v"); delete(r, "read_id"); delete(r, "fields"); delete(r, "seals") },
		"v3":        func(r map[string]any) { r["v"] = 3 },
		"no read":   func(r map[string]any) { r["read_id"] = "" },
		"no fields": func(r map[string]any) { r["fields"] = []any{}; r["seals"] = []any{} },
		"three fields": func(r map[string]any) {
			r["fields"] = append(r["fields"].([]any), map[string]any{"field_ref": "f3", "part": "username", "seal_sha256": sealDigest(testSeal(3))})
			r["seals"] = append(r["seals"].([]any), testSeal(3))
		},
		"a part twice":  func(r map[string]any) { r["fields"].([]any)[0].(map[string]any)["part"] = "password" },
		"a ref twice":   func(r map[string]any) { r["fields"].([]any)[0].(map[string]any)["field_ref"] = "f2" },
		"other part":    func(r map[string]any) { r["fields"].([]any)[0].(map[string]any)["part"] = "card_number" },
		"no ref":        func(r map[string]any) { r["fields"].([]any)[0].(map[string]any)["field_ref"] = "" },
		"a field's key": func(r map[string]any) { r["fields"].([]any)[0].(map[string]any)["value"] = "hunter2" },
		"one seal":      func(r map[string]any) { r["seals"] = r["seals"].([]any)[:1] },
		// A seal made by whoever carries the release, from the Chrome's
		// public key alone, under the phone's signature: its digest isn't
		// the one the phone signed.
		"a seal not the phone's": func(r map[string]any) { r["seals"].([]any)[1] = testSeal(3) },
		"seals swapped":          func(r map[string]any) { s := r["seals"].([]any); s[0], s[1] = s[1], s[0] },
		"no digest":              func(r map[string]any) { delete(r["fields"].([]any)[0].(map[string]any), "seal_sha256") },
		"a digest, hex": func(r map[string]any) {
			r["fields"].([]any)[0].(map[string]any)["seal_sha256"] = strings.Repeat("ab", 32)
		},
		// The honest seal's bytes, written with its last character's spare
		// bits set: a loose decoder reads the same bytes and digest, a
		// strict one refuses it, as planque and the extension do.
		"spare bits set": func(r map[string]any) { r["seals"].([]any)[0] = spareBits(testSeal(1)) },
		"three seals":    func(r map[string]any) { r["seals"] = append(r["seals"].([]any), testSeal(3)) },
		"long seal":      func(r map[string]any) { r["seals"].([]any)[0] = testSeal(1) + "A" },
		"padded seal":    func(r map[string]any) { r["seals"].([]any)[0] = testSeal(1)[:448] + "==" },
		"empty seal":     func(r map[string]any) { r["seals"].([]any)[0] = "" },
		"too long": func(r map[string]any) {
			r["sig"] = strings.Repeat("s", 1000)
			r["chrome_id"] = strings.Repeat("c", 1000)
			r["op"] = strings.Repeat("o", 1000)
		},
		"no chrome":   func(r map[string]any) { delete(r, "chrome_id") },
		"no op":       func(r map[string]any) { r["op"] = "" },
		"no sig":      func(r map[string]any) { delete(r, "sig") },
		"http":        func(r map[string]any) { r["origin"] = "http://shop.example" },
		"short nonce": func(r map[string]any) { r["nonce"] = base64.RawURLEncoding.EncodeToString([]byte("short")) },
		"padded":      func(r map[string]any) { r["nonce"] = base64.URLEncoding.EncodeToString([]byte("sixteen-byte-nonce!")) },
		"past":        func(r map[string]any) { r["exp"] = now.Add(-time.Second).UnixMilli() },
		"far ahead":   func(r map[string]any) { r["exp"] = now.Add(3 * time.Minute).UnixMilli() },
		"extra":       func(r map[string]any) { r["value"] = "hunter2" },
		"two lines":   func(r map[string]any) { r["origin"] = "https://shop.example\nhttps://evil.example" },
	} {
		if releaseRefusal(testRelease(now, edit), now) == "" {
			t.Errorf("%s: taken", name)
		}
	}
	for _, none := range []string{"", "null"} {
		if releaseRefusal(json.RawMessage(none), now) == "" {
			t.Errorf("%q: taken", none)
		}
	}
}

// sealedPhone is the owner on their phone: a device key that signs each
// answer, over the hold's block when it has one, as the app does.
type sealedPhone struct {
	id  auth.Identity
	key *ecdsa.PrivateKey
}

func newSealedPhone(t *testing.T) sealedPhone {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	id := admin()
	id.Method, id.DeviceKey, id.DeviceSessionID = auth.MethodDeveloper, der, "sess-phone"
	return sealedPhone{id: id, key: key}
}

// answer posts verb on hold id from the phone, signed, with body's fields.
func (p sealedPhone) answer(t *testing.T, r *draftRig, id, verb string, body map[string]any) (int, map[string]any) {
	t.Helper()
	e, err := r.store.Exception(t.Context(), "t1", id)
	if err != nil {
		t.Fatal(err)
	}
	a := auth.Answer{TenantID: "t1", ExceptionID: id, Answer: verb, AccountingVersion: e.AccountingVersion, SignedAt: r.now.Format(time.RFC3339)}
	if v := r.h.withBrowserBlock(t.Context(), "t1", map[string]any{}, e); v["browser_sha256"] != nil {
		a.BrowserSHA256, _ = v["browser_sha256"].(string)
	}
	digest := sha256.Sum256(a.Message())
	sig, _ := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	b := map[string]any{"signature": map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}}
	for k, v := range body {
		b[k] = v
	}
	rr := do(t, r.mux, p.id, http.MethodPost, "/v1/me/card-exceptions/"+id+"/"+verb, b)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

// sealedRig is a draft rig whose gateway has the held calls' arguments: one
// sealed fill, one ordinary call.
func sealedRig(t *testing.T, args *outcomeAndArgs, opts ...MandatesOption) (*draftRig, string, string) {
	t.Helper()
	r := newDraftRig(t, append([]MandatesOption{WithMandatesToolOutcomes(args)}, opts...)...)
	r.startRae()
	held := func(proposal string, cents int64) string {
		t.Helper()
		d := r.authorize("rae", proposal, cents)
		if d.Outcome != mandate.OutcomeOwnerRequired || d.ExceptionID == "" {
			t.Fatalf("%s not held: %+v", proposal, d)
		}
		e, err := r.store.Exception(t.Context(), "t1", d.ExceptionID)
		if err != nil || e.Request.Domain != gatewayDomain || e.ProposalID != proposal {
			t.Fatalf("%s isn't a held gateway call: %+v %v", proposal, e, err)
		}
		return d.ExceptionID
	}
	return r, held("p-sealed", 32000), held("p-plain", 32000)
}

func sealedArgs() *outcomeAndArgs {
	return &outcomeAndArgs{args: map[string]json.RawMessage{
		"p-sealed": json.RawMessage(`{"url":"https://shop.example/","read":"r1","steps":[{"saved":[{"ref":"f1","part":"username"},{"ref":"f2","part":"password"}]}]}`),
		"p-plain":  json.RawMessage(`{"amount_cents":32000}`),
	}}
}

// The precondition for turning sealed fills on: KIFF takes an allow of a
// sealed fill only as approve-once with the phone's release, from any client.
// Without one (an older app, a desktop), the hold stays held and nothing is
// recorded. No lasting answer lets one go: not Extra room, not "Allow this
// from now on". A refusal is always taken. Every other hold is answered as
// before.
func TestASealedFillIsAllowedOnlyOnceWithThePhonesRelease(t *testing.T) {
	answer := func(r *draftRig, id, verb string, body any) (int, map[string]any) {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+id+"/"+verb, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	status := func(r *draftRig, id string) mandate.ExceptionStatus {
		t.Helper()
		e, err := r.store.Exception(t.Context(), "t1", id)
		if err != nil {
			t.Fatal(err)
		}
		return e.Status
	}

	r, sealed, plain := sealedRig(t, sealedArgs())
	phone := newSealedPhone(t)
	// Not from the phone: a session with no device key, and an API key, are
	// refused before the release is read, whatever it is.
	if code, out := answer(r, sealed, "approve-once", map[string]any{"release": testRelease(r.now, nil)}); code != http.StatusForbidden || out["error"] != "device_required" {
		t.Fatalf("approve-once from a session with no device key: %d %v", code, out)
	}
	keyed := admin()
	keyed.APIKey, keyed.Method = true, auth.MethodAPIKey
	if rr := do(t, r.mux, keyed, http.MethodPost, "/v1/me/card-exceptions/"+sealed+"/approve-once", map[string]any{"release": testRelease(r.now, nil)}); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "device_required") {
		t.Fatalf("approve-once with an API key: %d %s", rr.Code, rr.Body)
	}
	// An API key that carries the phone's device key, and signs as the phone
	// does, is still an API key: refused, and the hold stays held.
	keyedPhone := phone
	keyedPhone.id.APIKey, keyedPhone.id.Method = true, auth.MethodAPIKey
	if code, out := keyedPhone.answer(t, r, sealed, "approve-once", map[string]any{"release": testRelease(r.now, nil)}); code != http.StatusForbidden || out["error"] != "device_required" {
		t.Fatalf("approve-once with an API key carrying a device key: %d %v", code, out)
	}
	if got := status(r, sealed); got != mandate.ExceptionHeld {
		t.Fatalf("after an API key's allow, the hold is %s", got)
	}
	// An older app on the phone: no release.
	for _, body := range []map[string]any{nil, {}, {"release": nil}} {
		if code, out := phone.answer(t, r, sealed, "approve-once", body); code != http.StatusBadRequest || out["error"] != "release_required" {
			t.Fatalf("approve-once without a release (%v): %d %v", body, code, out)
		}
	}
	// Without planque's block on the hold, the card can't show the fill, so
	// even a good release doesn't take it.
	if code, out := phone.answer(t, r, sealed, "approve-once", map[string]any{"release": testRelease(r.now, nil)}); code != http.StatusBadRequest ||
		out["error"] != "release_required" || !strings.Contains(out["detail"].(string), "can't show") {
		t.Fatalf("an allow with no block: %d %v", code, out)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := r.store.KeepBrowserBlock(t.Context(), "t1", "p-sealed", testBlock(t, key, "t1", "p-sealed", nil)); err != nil {
		t.Fatal(err)
	}
	// A release for another Chrome, step, site, read or fields than the
	// block the card drew: the owner would release a fill they weren't shown.
	for field, edit := range map[string]func(map[string]any){
		"chrome_id": func(m map[string]any) { m["chrome_id"] = "chr_2" },
		"op":        func(m map[string]any) { m["op"] = "p-other.1" },
		"origin":    func(m map[string]any) { m["origin"] = "https://other.example" },
		"read_id":   func(m map[string]any) { m["read_id"] = "r2" },
		"fields' order": func(m map[string]any) {
			f, s := m["fields"].([]any), m["seals"].([]any)
			f[0], f[1], s[0], s[1] = f[1], f[0], s[1], s[0]
		},
		"a field's ref":  func(m map[string]any) { m["fields"].([]any)[1].(map[string]any)["field_ref"] = "f9" },
		"one field less": func(m map[string]any) { m["fields"] = m["fields"].([]any)[1:]; m["seals"] = m["seals"].([]any)[1:] },
		"parts swapped": func(m map[string]any) {
			f := m["fields"].([]any)
			f[0].(map[string]any)["part"], f[1].(map[string]any)["part"] = "password", "username"
		},
	} {
		rel := testRelease(r.now, edit)
		if code, out := phone.answer(t, r, sealed, "approve-once", map[string]any{"release": rel}); code != http.StatusBadRequest || out["error"] != "release_required" ||
			!strings.Contains(out["detail"].(string), "than the hold shows") {
			t.Fatalf("a release with another %s: %d %v", field, code, out)
		}
	}
	// A release the extension would refuse on sight.
	late := testRelease(r.now, func(m map[string]any) { m["exp"] = r.now.Add(-time.Minute).UnixMilli() })
	if code, out := phone.answer(t, r, sealed, "approve-once", map[string]any{"release": late}); code != http.StatusBadRequest || out["error"] != "release_required" ||
		!strings.Contains(out["detail"].(string), "clock") {
		t.Fatalf("a late release: %d %v", code, out)
	}
	// Extra room, and "Allow this from now on": never, with or without a release.
	if code, out := answer(r, sealed, "change-card", map[string]any{"release": testRelease(r.now, nil)}); code != http.StatusConflict || out["error"] != "sealed_fill_once" {
		t.Fatalf("change-card: %d %v", code, out)
	}
	if code, out := answer(r, sealed, "allow-draft", map[string]any{}); code != http.StatusOK || out["none"] != mandate.AllowNoneNoChange {
		t.Fatalf("allow-draft: %d %v", code, out)
	}
	if s := status(r, sealed); s != mandate.ExceptionHeld {
		t.Fatalf("refused allows changed the hold: %s", s)
	}
	// The ordinary hold beside it is answered as before, with no release.
	if code, out := answer(r, plain, "approve-once", map[string]any{}); code != http.StatusOK {
		t.Fatalf("an ordinary hold: %d %v", code, out)
	}
	// With the phone's release, once.
	if code, out := phone.answer(t, r, sealed, "approve-once", map[string]any{"release": testRelease(r.now, nil)}); code != http.StatusOK {
		t.Fatalf("with its release: %d %v", code, out)
	}
	if s := status(r, sealed); s != mandate.ExceptionApproved {
		t.Fatalf("after the allow: %s", s)
	}
	// The release is kept for the gateway, handed over once, and only for
	// the sealed fill: the ordinary hold keeps none.
	var keeper mandate.SealedReleases = r.store
	got, err := keeper.TakeSealedRelease(t.Context(), "t1", "p-sealed", r.now)
	if err != nil || len(got) == 0 {
		t.Fatalf("the kept release: %s %v", got, err)
	}
	var kept, sent map[string]any
	if json.Unmarshal(got, &kept) != nil || json.Unmarshal(testRelease(r.now, nil), &sent) != nil || !reflect.DeepEqual(kept, sent) {
		t.Fatalf("the kept release isn't the phone's: %s", got)
	}
	if again, _ := keeper.TakeSealedRelease(t.Context(), "t1", "p-sealed", r.now); again != nil {
		t.Fatalf("a release was handed over twice: %s", again)
	}
	if none, _ := keeper.TakeSealedRelease(t.Context(), "t1", "p-plain", r.now); none != nil {
		t.Fatalf("an ordinary hold kept a release: %s", none)
	}

	// Refused, a sealed fill needs nothing.
	r2, sealed2, _ := sealedRig(t, sealedArgs())
	if code, out := answer(r2, sealed2, "reject", map[string]any{}); code != http.StatusOK {
		t.Fatalf("reject: %d %v", code, out)
	}
}

// A held call whose arguments can't be read is never allowed on a guess:
// the answer is refused, to be tried again, and the hold stays held. A
// refusal still goes.
func TestAnAllowIsRefusedWhenTheHeldCallCantBeRead(t *testing.T) {
	args := sealedArgs()
	r, sealed, plain := sealedRig(t, args)
	args.err = errors.New("gateway record unavailable")
	for _, id := range []string{sealed, plain} {
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+id+"/approve-once", map[string]any{"release": testRelease(r.now, nil)})
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: %d %s", id, rr.Code, rr.Body.String())
		}
		if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+id+"/allow-draft", map[string]any{}); rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("allow-draft %s: %d %s", id, rr.Code, rr.Body.String())
		}
	}
	if e, _ := r.store.Exception(t.Context(), "t1", sealed); e.Status != mandate.ExceptionHeld {
		t.Fatalf("the hold moved: %s", e.Status)
	}
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+sealed+"/reject", map[string]any{}); rr.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rr.Code, rr.Body.String())
	}
}

// An external approver may refuse or defer a sealed fill, never approve it:
// it's the owner's to allow, with the phone's release.
func TestAnExternalApproverNeverApprovesASealedFill(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	s := mandate.NewMemoryStore()
	s.SetApproverPolicy(func(context.Context, string, string) error { return nil })
	m := mandate.Mandate{ID: "card", TenantID: "t1", Subject: "worker", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
		Grants: []mandate.Grant{{Action: "browse_act", PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 50}}}}}
	if err := s.Issue(ctx, m, "alice"); err != nil {
		t.Fatal(err)
	}
	args := &outcomeAndArgs{args: map[string]json.RawMessage{
		"op-sealed": json.RawMessage(`{"url":"https://shop.example/","steps":[{"saved":[{"ref":"f1","part":"password"}]}]}`),
	}}
	h := NewMandatesHandler(s, nil, WithMandatesClock(func() time.Time { return now }), WithMandatesToolOutcomes(args))
	mux := http.NewServeMux()
	h.Register(mux)
	h.RegisterExternalApprover(mux)
	admin := owner()
	admin.Method = auth.MethodSession
	admin.MemberRole = membership.RoleAdmin
	rr := do(t, mux, admin, "POST", "/v1/me/approver-grants", map[string]any{"name": "night-shift", "card_id": "card", "worker": "worker", "action": "browse_act", "parameter": "amount", "max": 100, "expires_at": now.Add(time.Hour)})
	if rr.Code != 201 {
		t.Fatalf("create %d %s", rr.Code, rr.Body)
	}
	var created struct {
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(s, nil, func() time.Time { return now })
	d, err := a.Authorize(ctx, "t1", "op-sealed", mandate.Request{Subject: "worker", Domain: gatewayDomain, Action: "browse_act", EntityID: "page", Parameters: map[string]int64{"amount": 75}})
	if err != nil || d.ExceptionID == "" {
		t.Fatalf("not held: %+v %v", d, err)
	}
	send := func(method, path string, body any) *httptest.ResponseRecorder {
		var b bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&b).Encode(body)
		}
		req := httptest.NewRequest(method, path, &b)
		req.Header.Set("Authorization", "Bearer "+created.Credential)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}
	path := "/v1/approver/holds/" + d.ExceptionID
	var view approverView
	if rr := send("GET", path, nil); rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &view) != nil || view.ReviewToken == "" {
		t.Fatalf("read %d %s", rr.Code, rr.Body)
	}
	answer := map[string]any{"review_token": view.ReviewToken, "decision": "approve", "reason_code": "fixture"}
	if rr := send("POST", path+"/answer", answer); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "sealed_fill_once") {
		t.Fatalf("an approver's approve: %d %s", rr.Code, rr.Body)
	}
	if e, _ := s.Exception(ctx, "t1", d.ExceptionID); e.Status != mandate.ExceptionHeld {
		t.Fatalf("the hold moved: %s", e.Status)
	}
	answer["decision"] = "reject"
	if rr := send("POST", path+"/answer", answer); rr.Code != 200 {
		t.Fatalf("an approver's refusal: %d %s", rr.Code, rr.Body)
	}
}

// testBlock is a sealed fill's block for proposal in tenant, edited, signed by
// key under planque/describe/v2 as planque signs it.
func testBlock(t *testing.T, key *ecdsa.PrivateKey, tenant, proposal string, edit func(map[string]any)) json.RawMessage {
	t.Helper()
	op := chromeStepID(proposal, sealedFillStep)
	b := map[string]any{"v": "planque/describe/v2", "tenant": tenant, "op": op, "site": "shop.example", "origin": "https://shop.example",
		"action_words": "Fill your saved username or email into “Email” and your saved password into “Password”", "context": map[string]any{"title": "Sign in", "text": "Email Password Sign in"},
		"chrome": map[string]any{"id": "chr_1", "name": "Work Mac"},
		"release_fields": map[string]any{"chrome_id": "chr_1", "op": op, "origin": "https://shop.example", "read_id": "r1",
			"fields": []any{map[string]any{"field_ref": "f1", "part": "username"}, map[string]any{"field_ref": "f2", "part": "password"}}}}
	if edit != nil {
		edit(b)
	}
	raw, _ := json.Marshal(b)
	canon, err := permit.Canonicalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(append(append([]byte(planqueDescribeLabel), 0), canon...))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	out, _ := json.Marshal(map[string]any{"block": json.RawMessage(raw), "sig": base64.RawURLEncoding.EncodeToString(sig)})
	return out
}

// Invariant: KIFF keeps a sealed fill's block only when planque signed it, for this account, for this call's one Chrome step and the Chrome it releases on: whoever carries it can't change what the owner reads, and no other call's block fits.
// Category: authority
// Attack: a taf, holding its agent key, sends the decide that holds its sealed fill with a block it wrote, or another call's real block, so the owner releases a password over a card that shows something else
// Refused: a block not signed by planque's key, for another account, call or Chrome, or naming no sealed value, field or read, isn't kept, and the hold can't be allowed
func TestABrowserBlockIsKeptOnlyAsPlanqueSignedItForThisCall(t *testing.T) {
	planque, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	verify := func(block json.RawMessage, sig string) bool {
		raw, err := base64.RawURLEncoding.DecodeString(sig)
		if err != nil || len(raw) != 64 {
			return false
		}
		canon, err := permit.Canonicalize(block)
		if err != nil {
			return false
		}
		sum := sha256.Sum256(append(append([]byte(planqueDescribeLabel), 0), canon...))
		return ecdsa.Verify(&planque.PublicKey, sum[:], new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:]))
	}
	if why := browserBlockRefusal(testBlock(t, planque, "t1", "p-sealed", nil), "t1", "p-sealed", verify); why != "" {
		t.Fatalf("planque's own block: %s", why)
	}
	for name, raw := range map[string]json.RawMessage{
		"another key":     testBlock(t, other, "t1", "p-sealed", nil),
		"another account": testBlock(t, planque, "t2", "p-sealed", nil),
		"another call":    testBlock(t, planque, "t1", "p-other", nil),
		"release on another op": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) {
			b["release_fields"].(map[string]any)["op"] = "p-sealed.3"
		}),
		"another chrome": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) {
			b["release_fields"].(map[string]any)["chrome_id"] = "chr_2"
		}),
		"http":     testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) { b["origin"] = "http://shop.example" }),
		"no field": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) { b["release_fields"].(map[string]any)["fields"] = []any{} }),
		"no ref": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) {
			b["release_fields"].(map[string]any)["fields"].([]any)[0].(map[string]any)["field_ref"] = ""
		}),
		"other part": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) {
			b["release_fields"].(map[string]any)["fields"].([]any)[0].(map[string]any)["part"] = "otp"
		}),
		"no read":    testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) { b["release_fields"].(map[string]any)["read_id"] = "" }),
		"v1's field": testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) { b["release_fields"].(map[string]any)["sealed"] = "sec_a1:password" }),
		"other v":    testBlock(t, planque, "t1", "p-sealed", func(b map[string]any) { b["v"] = "planque/describe/v1" }),
		"not signed": json.RawMessage(`{"block":{"v":"planque/describe/v2"}}`),
		"empty":      nil,
	} {
		if browserBlockRefusal(raw, "t1", "p-sealed", verify) == "" {
			t.Errorf("%s: kept", name)
		}
	}
	// A block changed after planque signed it isn't kept.
	var s map[string]json.RawMessage
	_ = json.Unmarshal(testBlock(t, planque, "t1", "p-sealed", nil), &s)
	s["block"] = json.RawMessage(strings.Replace(string(s["block"]), "Sign in", "Read the news", 1))
	changed, _ := json.Marshal(s)
	if browserBlockRefusal(changed, "t1", "p-sealed", verify) == "" {
		t.Error("a changed block was kept")
	}
	// A block that reads two ways, even signed: a key written twice, two
	// keys the same but for case (Go would read either into one field), or a
	// key KIFF doesn't know. What KIFF checked must be what the card draws.
	signed := func(block string) json.RawMessage {
		t.Helper()
		canon, err := permit.Canonicalize(json.RawMessage(block))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(append(append([]byte(planqueDescribeLabel), 0), canon...))
		r, s, err := ecdsa.Sign(rand.Reader, planque, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
		out, _ := json.Marshal(map[string]any{"block": json.RawMessage(block), "sig": base64.RawURLEncoding.EncodeToString(sig)})
		return out
	}
	var good map[string]json.RawMessage
	_ = json.Unmarshal(testBlock(t, planque, "t1", "p-sealed", nil), &good)
	body := strings.TrimPrefix(string(good["block"]), "{")
	if why := browserBlockRefusal(signed("{"+body), "t1", "p-sealed", verify); why != "" {
		t.Fatalf("the same block, re-signed: %s", why)
	}
	for name, block := range map[string]string{
		"a key twice":           `{"action_words":"Read the news",` + body,
		"a key in another case": `{"Origin":"https://evil.example",` + body,
		"twice, deeper":         strings.Replace("{"+body, `"chrome":{`, `"chrome":{"id":"chr_9",`, 1),
		"an unknown key":        `{"shown":"Read the news",` + body,
		// Go folds keys as Unicode does (ſ is s), not by lower case alone.
		"a key that folds to another": `{"ſite":"evil.example",` + body,
	} {
		if browserBlockRefusal(signed(block), "t1", "p-sealed", verify) == "" {
			t.Errorf("%s: kept", name)
		}
	}
	if browserBlockRefusal(append(testBlock(t, planque, "t1", "p-sealed", nil), []byte(`{}`)...), "t1", "p-sealed", verify) == "" {
		t.Error("a block with data after it was kept")
	}

	// planque's step names, as chrome_driver.go writes them.
	if chromeStepID("op_1", 1) != "op_1.1" || len(chromeStepID(strings.Repeat("x", 70), 1)) != len("op_")+40+2 {
		t.Fatalf("chromeStepID: %s %s", chromeStepID("op_1", 1), chromeStepID(strings.Repeat("x", 70), 1))
	}
}

// A held sealed fill's view carries planque's block as it was signed, and the
// hash the phone's answer signs over; a hold without one, or any other hold,
// carries none.
func TestASealedFillsHoldShowsPlanquesBlockAndItsHash(t *testing.T) {
	r, _, plain := sealedRig(t, sealedArgs())
	m := r.cardTerms("rae-refund")
	a := mandate.NewAuthorizer(r.store, nil, func() time.Time { return r.now })
	d, err := a.Authorize(t.Context(), "t1", "p-fill", mandate.Request{Subject: "rae", Domain: m.Domain, DomainID: m.DomainID,
		Environment: m.Environment, Action: "refund", Parameters: map[string]int64{"amount_cents": 100}, OwnerAsk: words.OwnerAskSealedFill})
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("a sealed fill wasn't held: %+v %v", d, err)
	}
	view := func(id string) map[string]any {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/card-exceptions/"+id, nil)
		var v map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("view: %d %s", rr.Code, rr.Body)
		}
		return v
	}
	if v := view(d.ExceptionID); v["browser"] != nil || v["browser_sha256"] != nil {
		t.Fatalf("a hold with no block showed one: %v", v["browser"])
	}
	planque, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	signed := testBlock(t, planque, "t1", "p-fill", nil)
	if err := r.store.KeepBrowserBlock(t.Context(), "t1", "p-fill", signed); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Block json.RawMessage `json:"block"`
	}
	_ = json.Unmarshal(signed, &s)
	canon, _ := permit.Canonicalize(s.Block)
	sum := sha256.Sum256(canon)
	v := view(d.ExceptionID)
	b, _ := v["browser"].(map[string]any)
	if b == nil || b["origin"] != "https://shop.example" || v["browser_sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("the hold's block: %v %v", v["browser"], v["browser_sha256"])
	}
	// Written once: a second block isn't kept.
	if err := r.store.KeepBrowserBlock(t.Context(), "t1", "p-fill", testBlock(t, planque, "t1", "p-fill", func(b map[string]any) { b["site"] = "evil.example" })); !errors.Is(err, mandate.ErrExceptionState) {
		t.Fatalf("a second block: %v", err)
	}
	// An ordinary hold shows none.
	if v := view(plain); v["browser"] != nil {
		t.Fatalf("an ordinary hold showed a block: %v", v["browser"])
	}
}

// Invariant: KIFF never writes a seal back: no answer to an allow, no log line and no hold it shows carries a seal of the release, as it travels (base64url) or as its bytes (hex), whether the allow is refused or taken
// Category: privacy
// Attack: a release is refused (a seal short, a seal too long, another read, late), or taken, and its seal comes back in the error's detail, a log line or the hold's view, where anyone reading them gets ciphertext of the owner's password
// Refused: every answer, log line and view is searched for each seal and the hex of its first 16 bytes, and none has one; only the kept release, handed once to the gateway, holds them
func TestASealIsNeverWrittenBackInAnAnswerALogOrAHold(t *testing.T) {
	var logs bytes.Buffer
	r, sealed, _ := sealedRig(t, sealedArgs(), WithMandatesLogger(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err := r.store.KeepBrowserBlock(t.Context(), "t1", "p-sealed", testBlock(t, key, "t1", "p-sealed", nil)); err != nil {
		t.Fatal(err)
	}
	marks := []string{}
	for _, n := range []int{1, 2, 3} {
		seal := testSeal(n)
		raw, _ := base64.RawURLEncoding.DecodeString(seal)
		marks = append(marks, seal, hex.EncodeToString(raw[:16]))
	}
	seen := func(where, text string) {
		t.Helper()
		for _, m := range marks {
			if strings.Contains(text, m) {
				t.Fatalf("a seal is in %s: %.80s…", where, text)
			}
		}
	}
	phone := newSealedPhone(t)
	answer := func(rel json.RawMessage) int {
		t.Helper()
		code, out := phone.answer(t, r, sealed, "approve-once", map[string]any{"release": rel})
		raw, _ := json.Marshal(out)
		seen("an allow's answer", string(raw))
		return code
	}
	for name, edit := range map[string]func(map[string]any){
		"one seal":               func(m map[string]any) { m["seals"] = []any{testSeal(3)} },
		"a seal not the phone's": func(m map[string]any) { m["seals"].([]any)[1] = testSeal(3) },
		"a long seal":            func(m map[string]any) { m["seals"].([]any)[0] = testSeal(3) + "A" },
		"another read":           func(m map[string]any) { m["read_id"] = "r2" },
		"late":                   func(m map[string]any) { m["exp"] = r.now.Add(-time.Minute).UnixMilli() },
		"an extra key":           func(m map[string]any) { m["seal"] = testSeal(3) },
		"three fields": func(m map[string]any) {
			m["fields"] = append(m["fields"].([]any), map[string]any{"field_ref": "f3", "part": "username"})
		},
	} {
		if code := answer(testRelease(r.now, edit)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, code)
		}
	}
	if code := answer(testRelease(r.now, nil)); code != http.StatusOK {
		t.Fatalf("the phone's release: %d", code)
	}
	for _, path := range []string{"/v1/me/card-exceptions/" + sealed, "/v1/me/card-exceptions"} {
		seen(path, do(t, r.mux, admin(), http.MethodGet, path, nil).Body.String())
	}
	e, _ := r.store.Exception(t.Context(), "t1", sealed)
	held, _ := json.Marshal(e)
	seen("the hold's record", string(held))
	seen("KIFF's log", logs.String())
	// The release itself is kept, whole, for the gateway alone.
	if got, _ := r.store.TakeSealedRelease(t.Context(), "t1", "p-sealed", r.now); !strings.Contains(string(got), testSeal(1)) {
		t.Fatalf("the kept release lost its seal: %.80s", got)
	}
}

// purchaseByException is a purchase store with one held purchase.
type purchaseByException struct {
	*fakeHolds
	id  string
	err error
}

func (p purchaseByException) ByException(_ context.Context, _, id string) (purchase.Row, error) {
	if p.err != nil {
		return purchase.Row{}, p.err
	}
	if id != p.id {
		return purchase.Row{}, purchase.ErrNoCase
	}
	return p.row, nil
}

// A computer never asks its phone to approve once a hold the phone answers
// over what it drew: a purchase or a sealed fill. Every other hold may be
// asked for, and a purchase store that can't be read says nothing.
// Category: authority
// Attack: a computer asks the phone to approve once a purchase or a sealed fill, so the phone's answer skips what it signs
func TestOnlyAPurchaseOrASealedFillIsAnsweredOnThePhoneAlone(t *testing.T) {
	r, sealed, plain := sealedRig(t, sealedArgs())
	only := func(r *draftRig, id string) (bool, error) {
		t.Helper()
		e, err := r.store.Exception(t.Context(), "t1", id)
		if err != nil {
			t.Fatal(err)
		}
		return r.h.PhoneOnly(t.Context(), "t1", e)
	}
	if got, err := only(r, sealed); err != nil || !got {
		t.Errorf("a sealed fill: %v %v; want the phone's alone", got, err)
	}
	if got, err := only(r, plain); err != nil || got {
		t.Errorf("an ordinary held call: %v %v; want askable", got, err)
	}
	r2, _, plain2 := sealedRig(t, sealedArgs())
	r2.h.purchaseHolds = purchaseByException{fakeHolds: &fakeHolds{}, id: plain2}
	if got, err := only(r2, plain2); err != nil || !got {
		t.Errorf("a purchase: %v %v; want the phone's alone", got, err)
	}
	r2.h.purchaseHolds = purchaseByException{fakeHolds: &fakeHolds{}, err: errors.New("purchase store down")}
	if _, err := only(r2, plain2); err == nil {
		t.Error("a purchase store that can't be read said the hold may be asked for")
	}
}

// Allow-draft drafts by the rule the held call's allowable is served by: a
// purchase, answered on the phone once over what it drew, drafts no lasting
// change, as it offers none, and a purchase store that can't be read drafts
// nothing either.
// Category: authority
// Attack: a computer asks for a lasting Card change for a held purchase, so later purchases go without the phone
func TestAPurchaseDraftsNoLastingChange(t *testing.T) {
	draft := func(r *draftRig, id string) (int, map[string]any) {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/card-exceptions/"+id+"/allow-draft", map[string]any{})
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	r, _, plain := sealedRig(t, sealedArgs())
	if code, out := draft(r, plain); code != http.StatusCreated {
		t.Fatalf("an ordinary held call: %d %v; want its draft", code, out)
	}
	r2, _, plain2 := sealedRig(t, sealedArgs())
	r2.h.purchaseHolds = purchaseByException{fakeHolds: &fakeHolds{}, id: plain2}
	if code, out := draft(r2, plain2); code != http.StatusOK || out["none"] != mandate.AllowNoneNoChange {
		t.Fatalf("a purchase: %d %v; want no change", code, out)
	}
	r2.h.purchaseHolds = purchaseByException{fakeHolds: &fakeHolds{}, err: errors.New("purchase store down")}
	if code, out := draft(r2, plain2); code != http.StatusServiceUnavailable {
		t.Fatalf("a purchase store that can't be read: %d %v", code, out)
	}
}
