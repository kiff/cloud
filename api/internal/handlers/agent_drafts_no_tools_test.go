package handlers

import (
	"bytes"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// phoneKey is a fresh P-256 key and its public half (SPKI DER).
func phoneKey(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return key, der
}

// phoneSubmit sends a draft's submit through KIFF's route policy, signed by key, as id, and answers its status and
// body.
func phoneSubmit(t *testing.T, srv http.Handler, id auth.Identity, key *ecdsa.PrivateKey, body any) (int, map[string]any) {
	t.Helper()
	return phonePost(t, srv, id, key, "/v1/me/agent-drafts", body)
}

// phonePost posts body to path, signed by the session's device key.
func phonePost(t *testing.T, srv http.Handler, id auth.Identity, key *ecdsa.PrivateKey, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage(id.Tenant, http.MethodPost, path, raw, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set(auth.DeviceSignatureHeader, "t="+ts+",v1="+base64.StdEncoding.EncodeToString(sig))
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// Coach talks before its own Cards (work#594): a phone's submit of Setup's no_tools draft issues nothing, so the
// device key's signature makes it, with no fingerprint. A draft with Cards gives authority, so from a session that
// has an approval key it counts only with that key's signature; a session from before approval keys signs it with
// its device key, as before. A view-only session makes neither.
// Category: authority
// Attack: code holding only the phone's device key issues Cards by calling them a draft
func TestOnlyANoToolsDraftIsSubmittedWithTheDeviceKey(t *testing.T) {
	r := newDraftRig(t)
	srv := auth.DefaultRoutePolicy().Wrap(r.mux)
	deviceKey, deviceDER := phoneKey(t)
	approvalKey, approvalDER := phoneKey(t)
	phone := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", ApprovalKey: approvalDER}

	// A taf's no_tools draft gives it a key, so it needs the approval, before Setup has a key as after: the device
	// key is refused and nothing is drafted.
	nora := map[string]any{"agent_id": "nora", "label": "Nora", "no_tools": true}
	if code, d := phoneSubmit(t, srv, phone, deviceKey, nora); code != http.StatusForbidden || d["error"] != "critical_key_required" {
		t.Fatalf("a taf's no_tools draft signed by the device key: %d %v", code, d)
	}
	if code, d := phoneSubmit(t, srv, phone, approvalKey, nora); code != http.StatusCreated || d["claim_secret"] == nil {
		t.Fatalf("a taf's no_tools draft signed by the approval key: %d %v", code, d)
	}

	// Coach's agent, before its Cards: the device key alone.
	code, d := phoneSubmit(t, srv, phone, deviceKey, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true})
	if code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("Setup's no_tools draft signed by the device key: %d %v", code, d)
	}
	secret, _ := d["claim_secret"].(string)
	code, got := r.claim(d["id"].(string), secret)
	if code != http.StatusOK || !slices.Equal(asStrings(got["roles"]), []string{auth.RoleSetupReader}) {
		t.Fatalf("Setup's first claim: %d %v", code, got)
	}

	// Its first Cards: the device key is refused, and nothing is issued.
	cards := map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "cards": []any{card("setup-refund", auth.SetupAgentID)}}
	if code, d := phoneSubmit(t, srv, phone, deviceKey, cards); code != http.StatusForbidden || d["error"] != "critical_key_required" {
		t.Fatalf("Setup's Cards signed by the device key: %d %v", code, d)
	}
	if r.cardActive("setup-refund") {
		t.Fatal("a Card was issued on the device key's signature")
	}
	// With the approval key, they're issued, and no claim secret comes back: Setup's key acts under them.
	code, d = phoneSubmit(t, srv, phone, approvalKey, cards)
	if code != http.StatusCreated || d["status"] != "confirmed" || !r.cardActive("setup-refund") {
		t.Fatalf("Setup's Cards signed by the approval key: %d %v", code, d)
	}
	if _, has := d["claim_secret"]; has {
		t.Fatalf("a claim secret for Setup, which has a key: %v", d)
	}

	// A taf's Cards, the same.
	taf := map[string]any{"agent_id": "nora", "label": "Nora", "cards": []any{card("nora-refund", "nora")}}
	if code, d := phoneSubmit(t, srv, phone, deviceKey, taf); code != http.StatusForbidden || d["error"] != "critical_key_required" {
		t.Fatalf("a taf's Cards signed by the device key: %d %v", code, d)
	}

	// A session from before approval keys signs Cards with its device key, as it always has.
	old := phone
	old.ApprovalKey, old.DeviceSessionID = nil, "sess-old"
	taf["label"] = "Nora, from an older phone" // another request, not the refused one replayed
	if code, d := phoneSubmit(t, srv, old, deviceKey, taf); code != http.StatusCreated || !r.cardActive("nora-refund") {
		t.Fatalf("a taf's Cards from a session without an approval key: %d %v", code, d)
	}

	// A view-only session submits no draft, not even one with no tools.
	view := phone
	view.ApprovalMode, view.DeviceSessionID = auth.ApprovalModeView, "sess-view"
	if code, d := phoneSubmit(t, srv, view, deviceKey, map[string]any{"agent_id": "rae", "label": "Rae", "no_tools": true}); code != http.StatusForbidden || d["error"] != "view_only" {
		t.Fatalf("a view-only session's no_tools draft: %d %v", code, d)
	}
}

// Setup holds one key: once it has a live one, a claim for Setup mints none, whichever path a claim secret came by,
// and a new draft for Setup answers no claim secret. A taf's later Cards draft still mints its key
// (TestASetupKeyIsKnownByItsAgent).
// Category: authority
// Attack: a claim secret that got out mints a second Coach key
func TestSetupsClaimMintsOneKey(t *testing.T) {
	r := newDraftRig(t)
	// Two drafts for Setup before it has a key: each answers a secret.
	_, first := r.submit(admin(), map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true})
	_, second := r.submit(admin(), map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true})
	s1, _ := first["claim_secret"].(string)
	s2, _ := second["claim_secret"].(string)
	if s1 == "" || s2 == "" {
		t.Fatalf("Setup's drafts before its key: %v, %v", first, second)
	}
	if code, got := r.claim(first["id"].(string), s1); code != http.StatusOK {
		t.Fatalf("Setup's first claim: %d %v", code, got)
	}
	code, got := r.claim(second["id"].(string), s2)
	if code != http.StatusConflict || !strings.Contains(got["error"].(string), "Setup already has a key") {
		t.Fatalf("a second claim for Setup: %d %v", code, got)
	}
	keys, err := r.keys.ListActive(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, k := range keys {
		if k.AgentID == auth.SetupAgentID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("Setup's live keys: %d, want 1", n)
	}
	// A draft for Setup now answers no secret, and the second draft's secret still mints nothing.
	if _, d := r.submit(admin(), map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "cards": []any{card("setup-refund", auth.SetupAgentID)}}); d["claim_secret"] != nil {
		t.Fatalf("Setup's Cards draft with a key: %v", d)
	}
	if code, _ := r.claim(second["id"].(string), s2); code != http.StatusConflict {
		t.Fatalf("the second claim, again: %d", code)
	}
}

// Setup's first key is the only one the device key makes: once Setup has held one, even revoked, another needs the
// approval, and the approval's draft answers a claim secret again.
// Category: authority
// Attack: code holding the device key revokes Coach's key, then mints itself a new one with no fingerprint
func TestARevokedSetupKeyNeedsAnApprovalForAnother(t *testing.T) {
	r := newDraftRig(t)
	srv := auth.DefaultRoutePolicy().Wrap(r.mux)
	deviceKey, deviceDER := phoneKey(t)
	approvalKey, approvalDER := phoneKey(t)
	phone := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", ApprovalKey: approvalDER}
	coach := map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true}
	code, d := phoneSubmit(t, srv, phone, deviceKey, coach)
	if code != http.StatusCreated {
		t.Fatalf("Setup's first no_tools draft: %d %v", code, d)
	}
	code, got := r.claim(d["id"].(string), d["claim_secret"].(string))
	if code != http.StatusOK {
		t.Fatalf("Setup's first claim: %d %v", code, got)
	}
	if err := r.keys.Revoke(t.Context(), got["key_id"].(string), time.Now()); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	coach["label"] = "Coach, again" // another request, not the first replayed
	if code, d := phoneSubmit(t, srv, phone, deviceKey, coach); code != http.StatusForbidden || d["error"] != "critical_key_required" {
		t.Fatalf("Setup's no_tools draft after its key was revoked, on the device key: %d %v", code, d)
	}
	code, d = phoneSubmit(t, srv, phone, approvalKey, coach)
	secret, _ := d["claim_secret"].(string)
	if code != http.StatusCreated || secret == "" {
		t.Fatalf("Setup's no_tools draft after its key was revoked, on the approval key: %d %v", code, d)
	}
	if code, got := r.claim(d["id"].(string), secret); code != http.StatusOK {
		t.Fatalf("Setup's claim after the approval: %d %v", code, got)
	}
}

// Two claims for Setup at once, each with its own draft's secret, mint one key: the check and the insert are one
// step in the key store, and the other claim answers 409 and is undone.
// Category: authority
// Attack: two claim secrets sent together both pass the live-key read and mint two Coach keys
func TestParallelSetupClaimsMintOneKey(t *testing.T) {
	const n = 8
	r := newDraftRig(t)
	ids, secrets := make([]string, n), make([]string, n)
	for i := range n {
		_, d := r.submit(admin(), map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach " + strconv.Itoa(i), "no_tools": true})
		ids[i], secrets[i] = d["id"].(string), d["claim_secret"].(string)
		if secrets[i] == "" {
			t.Fatalf("draft %d: no claim secret: %v", i, d)
		}
	}
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i], _ = r.claim(ids[i], secrets[i])
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for i, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
		default:
			t.Fatalf("claim %d: %d", i, c)
		}
	}
	live, _, err := r.keys.AgentKeys(t.Context(), "t1", auth.SetupAgentID)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := r.keys.ListActive(t.Context(), "t1")
	if ok != 1 || !live || len(keys) != 1 {
		t.Fatalf("parallel claims: %d minted, %d live keys (codes %v)", ok, len(keys), codes)
	}
}

// A Setup draft the device key made before Setup's first key mints nothing once Setup has been given a key, even
// after that key is revoked: the device key's drafts are claimed while Setup has never held a key, or not at all.
// Category: authority
// Attack: code holding the device key makes two Setup drafts, claims one, revokes its key, and claims the other for a
// new key with no fingerprint
func TestADeviceKeySetupDraftIsVoidOnceSetupHasHeldAKey(t *testing.T) {
	r := newDraftRig(t)
	srv := auth.DefaultRoutePolicy().Wrap(r.mux)
	deviceKey, deviceDER := phoneKey(t)
	_, approvalDER := phoneKey(t)
	phone := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", ApprovalKey: approvalDER}
	var ids, secrets []string
	for _, label := range []string{"Coach", "Coach, kept"} {
		code, d := phoneSubmit(t, srv, phone, deviceKey, map[string]any{"agent_id": auth.SetupAgentID, "label": label, "no_tools": true})
		if code != http.StatusCreated {
			t.Fatalf("Setup's device-key draft %q: %d %v", label, code, d)
		}
		ids, secrets = append(ids, d["id"].(string)), append(secrets, d["claim_secret"].(string))
	}
	r.now = r.now.Add(time.Minute)
	code, got := r.claim(ids[0], secrets[0])
	if code != http.StatusOK {
		t.Fatalf("the first claim: %d %v", code, got)
	}
	if err := r.keys.Revoke(t.Context(), got["key_id"].(string), r.now); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	code, got = r.claim(ids[1], secrets[1])
	if code != http.StatusConflict || !strings.Contains(got["error"].(string), "after this draft was made") {
		t.Fatalf("the kept draft's claim after the revoke: %d %v", code, got)
	}
	if live, _, _ := r.keys.AgentKeys(t.Context(), "t1", auth.SetupAgentID); live {
		t.Fatal("a Setup key was minted from a draft made before Setup's last key")
	}
}

func asStrings(v any) []string {
	var out []string
	for _, x := range asAnyList(v) {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

func asAnyList(v any) []any {
	l, _ := v.([]any)
	return l
}

// Coach talks on a computer that can't approve: a view-only session may submit the one draft that grants
// nothing, Setup's no_tools draft while Setup has never held a key, and gets no claim secret for it, so the device
// never holds what mints Coach's key. Every other draft from it is refused as view-only: a taf's no_tools draft, any
// draft with Cards (Coach's own included), and Setup's no_tools draft once Setup has held a key, revoked or not.
// Category: authority
// Attack: a computer that approves nothing makes Coach's draft and claims Coach's key for itself
func TestAViewOnlySessionStartsCoachAndHoldsNoClaim(t *testing.T) {
	r := newDraftRig(t)
	srv := auth.DefaultRoutePolicy().Wrap(r.mux)
	deviceKey, deviceDER := phoneKey(t)
	view := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-view",
		ApprovalMode: auth.ApprovalModeView}
	refused := func(what string, body map[string]any) {
		t.Helper()
		if code, d := phoneSubmit(t, srv, view, deviceKey, body); code != http.StatusForbidden || d["error"] != "view_only" {
			t.Fatalf("%s from a view-only session: %d %v", what, code, d)
		}
	}

	// Before Setup has a key: a taf's no_tools draft and Coach's Cards are refused.
	refused("a taf's no_tools draft", map[string]any{"agent_id": "nora", "label": "Nora", "no_tools": true})
	refused("Coach's Cards", map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "cards": []any{card("setup-refund", auth.SetupAgentID)}})
	refused("a taf's Cards", map[string]any{"agent_id": "nora", "label": "Nora", "cards": []any{card("nora-refund", "nora")}})
	if r.cardActive("setup-refund") || r.cardActive("nora-refund") {
		t.Fatal("a Card was issued from a view-only session")
	}

	// Coach's first draft: made, with no claim secret.
	code, d := phoneSubmit(t, srv, view, deviceKey, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true})
	if code != http.StatusCreated {
		t.Fatalf("Setup's first no_tools draft from a view-only session: %d %v", code, d)
	}
	if _, has := d["claim_secret"]; has {
		t.Fatalf("a view-only session was handed a claim secret: %v", d)
	}
	id, _ := d["id"].(string)
	if id == "" {
		t.Fatalf("no draft id: %v", d)
	}
	// Nothing the device could send claims it: no secret, a made-up one, or its own session's.
	for _, secret := range []string{"", "kiff_claim_madeup", "sess-view"} {
		if code, got := r.claim(id, secret); code == http.StatusOK {
			t.Fatalf("a claim with %q minted a key: %v", secret, got)
		}
	}
	if live, _, _ := r.keys.AgentKeys(t.Context(), "t1", auth.SetupAgentID); live {
		t.Fatal("Setup holds a key after the device's claims")
	}

	// Once Setup has held a key (made from a phone that can approve, then revoked), the view-only session's no_tools
	// draft for Setup is refused too.
	phoneKeyPriv, phoneDER := phoneKey(t)
	phone := view
	phone.ApprovalMode, phone.DeviceSessionID, phone.DeviceKey = "", "sess-phone", phoneDER
	r.now = r.now.Add(time.Minute)
	code, d = phoneSubmit(t, srv, phone, phoneKeyPriv, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach, from the phone", "no_tools": true})
	secret, _ := d["claim_secret"].(string)
	if code != http.StatusCreated || secret == "" {
		t.Fatalf("Setup's no_tools draft from a phone: %d %v", code, d)
	}
	code, got := r.claim(d["id"].(string), secret)
	if code != http.StatusOK {
		t.Fatalf("the phone's claim: %d %v", code, got)
	}
	refused("Setup's no_tools draft once Setup holds a key", map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach, again", "no_tools": true})
	if err := r.keys.Revoke(t.Context(), got["key_id"].(string), time.Now()); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	refused("Setup's no_tools draft once Setup's key is revoked", map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach, once more", "no_tools": true})
}

// With tafs cloud's key configured, Coach's first draft from a view-only session carries its claim secret sealed to
// that key, bound to the account, the draft and the draft's expiry: the device can't read it, and tafs cloud, which
// opens it, claims Coach's key with it. A phone that can approve still gets the claim secret itself, and no seal.
// Category: authority
// Attack: a view-only device reads or reuses the sealed claim to claim Coach's key for itself
func TestAViewOnlySessionCarriesTheClaimSealedToTafsCloud(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := agentdrafts.ParseClaimSealKey("tc-test:" + base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	r := newDraftRig(t, WithMandatesClaimSeal(key))
	srv := auth.DefaultRoutePolicy().Wrap(r.mux)
	deviceKey, deviceDER := phoneKey(t)
	view := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-view",
		ApprovalMode: auth.ApprovalModeView}

	// The phone path is as it was: the claim secret, no seal.
	phoneKeyPriv, phoneDER := phoneKey(t)
	phone := view
	phone.ApprovalMode, phone.DeviceSessionID, phone.DeviceKey = "", "sess-phone", phoneDER
	code, d := phoneSubmit(t, srv, phone, phoneKeyPriv, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach, from the phone", "no_tools": true})
	if code != http.StatusCreated || d["claim_secret"] == nil || d["sealed_claim"] != nil {
		t.Fatalf("a phone's Setup draft: %d %v", code, d)
	}

	r.now = r.now.Add(time.Minute)
	code, d = phoneSubmit(t, srv, view, deviceKey, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "no_tools": true})
	if code != http.StatusCreated {
		t.Fatalf("Setup's first no_tools draft from a view-only session: %d %v", code, d)
	}
	if _, has := d["claim_secret"]; has {
		t.Fatalf("a view-only session was handed a claim secret: %v", d)
	}
	sealed, _ := d["sealed_claim"].(string)
	id, _ := d["id"].(string)
	if !strings.HasPrefix(sealed, "tc-test.") || id == "" {
		t.Fatalf("no sealed claim under the configured key id: %v", d)
	}
	// The device can't claim with what it holds: the sealed claim itself is no secret.
	if code, got := r.claim(id, sealed); code == http.StatusOK {
		t.Fatalf("the sealed claim, sent as is, minted a key: %v", got)
	}
	// It opens only for this account and this draft, before the draft expires.
	for _, c := range []struct{ tenant, draft, agent string }{{"t2", id, auth.SetupAgentID}, {"t1", "drf_other", auth.SetupAgentID}, {"t1", id, "nora"}} {
		if _, err := agentdrafts.OpenSealedClaim("tc-test", priv, sealed, c.tenant, c.draft, c.agent, r.now); err == nil {
			t.Fatalf("the sealed claim opened for %s/%s/%s", c.tenant, c.draft, c.agent)
		}
	}
	if _, err := agentdrafts.OpenSealedClaim("tc-test", priv, sealed, "t1", id, auth.SetupAgentID, r.now.Add(25*time.Hour)); err == nil {
		t.Fatal("the sealed claim opened past the draft's expiry")
	}
	// tafs cloud opens it and claims Coach's key.
	secret, err := agentdrafts.OpenSealedClaim("tc-test", priv, sealed, "t1", id, auth.SetupAgentID, r.now)
	if err != nil {
		t.Fatalf("tafs cloud's open: %v", err)
	}
	if code, got := r.claim(id, secret); code != http.StatusOK || got["key_id"] == nil {
		t.Fatalf("tafs cloud's claim with the opened secret: %d %v", code, got)
	}
}

// Only Coach's first draft is sealed for a view-only session. Any other draft one reaches the submit with (a restore,
// a redraft, or a route added later) carries neither the claim secret nor a sealed claim, even with tafs cloud's key
// configured.
// Category: authority
// Attack: a view-only device gets another agent's claim sealed to tafs cloud and has it claimed
func TestOnlyCoachsFirstDraftIsSealedForAViewOnlySession(t *testing.T) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := agentdrafts.ParseClaimSealKey("tc-test:" + base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	r := newDraftRig(t, WithMandatesClaimSeal(key))
	_, deviceDER := phoneKey(t)
	view := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-view",
		ApprovalMode: auth.ApprovalModeView}
	submit := func(agentID string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts", nil)
		req = req.WithContext(auth.WithIdentity(req.Context(), view))
		rec := httptest.NewRecorder()
		r.h.submitDraft(rec, req, view, "t1", agentID, agentID, nil, true, false, retiring{})
		var d map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &d)
		if rec.Code != http.StatusCreated {
			t.Fatalf("submit %s: %d %v", agentID, rec.Code, d)
		}
		return d
	}
	// A taf's no_tools draft reaching the submit from a view-only session: a secret is minted (the agent has no
	// key), and neither it nor its seal is handed out.
	if d := submit("nora"); d["claim_secret"] != nil || d["sealed_claim"] != nil {
		t.Fatalf("a view-only session's draft for another agent carries a claim: %v", d)
	}
	// Coach's own first draft is sealed, as the route gives it.
	r.now = r.now.Add(time.Minute)
	if d := submit(auth.SetupAgentID); d["claim_secret"] != nil || d["sealed_claim"] == nil {
		t.Fatalf("Coach's first draft from a view-only session: %v", d)
	}

	// A restore from a view-only session, through the route: a revision, with no claim either way.
	r.startRae()
	rr := do(t, r.mux, view, http.MethodPost, "/v1/me/agent-drafts/restore", map[string]any{"agent_id": "rae", "label": "Back",
		"revisions": []any{map[string]any{"id": "rae-refund", "revision": 1}}})
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	if d["claim_secret"] != nil || d["sealed_claim"] != nil {
		t.Fatalf("a view-only restore carries a claim: %d %v", rr.Code, d)
	}
}

// The policy lets a view-only session through to one by-body route's handler only, the draft submit, which checks
// it itself. A by-body route added later is refused at the policy, before its handler.
// Category: authority
// Attack: a new route that grants authority by its body is reached from a computer that approves nothing
func TestAViewOnlySessionReachesOnlyTheDraftSubmitByBody(t *testing.T) {
	if !slices.Equal(auth.ViewOnlyByBodyRules, []string{"POST /v1/me/agent-drafts"}) {
		t.Fatalf("the by-body routes a view-only session reaches: %v", auth.ViewOnlyByBodyRules)
	}
	const added = "POST /v1/me/agent-drafts/{id}/grant-more"
	signed, byBody := auth.PhoneSignedRules, auth.PhoneApprovalByBodyRules
	auth.PhoneSignedRules = append(slices.Clone(signed), added)
	auth.PhoneApprovalByBodyRules = append(slices.Clone(byBody), added)
	t.Cleanup(func() { auth.PhoneSignedRules, auth.PhoneApprovalByBodyRules = signed, byBody })
	mux := http.NewServeMux()
	reached := false
	mux.HandleFunc(added, func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusOK) })
	srv := auth.DefaultRoutePolicy().Wrap(mux)
	deviceKey, deviceDER := phoneKey(t)
	view := auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-view",
		ApprovalMode: auth.ApprovalModeView}
	if code, d := phonePost(t, srv, view, deviceKey, "/v1/me/agent-drafts/d1/grant-more", map[string]any{}); code != http.StatusForbidden || d["error"] != "view_only" || reached {
		t.Fatalf("a view-only session on a by-body route added later: %d %v (reached %v)", code, d, reached)
	}
}
