package handlers

import (
	"bytes"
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
	"strings"
	"testing"
	"time"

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
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage(id.Tenant, http.MethodPost, "/v1/me/agent-drafts", raw, ts))
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts", bytes.NewReader(raw))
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
