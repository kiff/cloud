package handlers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/permit"
)

// Invariant: what was approved is told by KIFF, once it's in force, and to whoever holds KIFF's word for that draft alone
// Category: authority
// Attack: a declined or half-approved draft is told as approved; a word for one draft, or for a resume, reads another one, or its Cards
// Refused: the nudge comes with the yes that put it in force and with nothing else; any other token is refused, and nothing of a Card is in the answer
func TestADraftsYesIsToldByKIFF(t *testing.T) {
	const iss, aud = "https://api.kiff.dev", "https://tafs.example/v1/kiff-yes"
	r := newDraftRig(t)
	told := 0
	r.h.approved = func() { told++ }
	_, first := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	id, version := jsonStr(first["id"]), jsonStr(first["version"])
	confirm := func(v string) int {
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]string{"version": v}).Code
	}

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	mux := http.NewServeMux()
	mux.Handle("GET "+ApprovedStepsPath, ApprovedSteps{Drafts: r.h.drafts, Iss: iss, Keys: []permit.PublicKey{key.Public()}, Now: func() time.Time { return r.now }})
	get := func(tenant, token string) (int, map[string]any, string) {
		req := httptest.NewRequest(http.MethodGet, "/v1/approved-steps/"+tenant, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var v map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return rec.Code, v, rec.Body.String()
	}
	step := func(tenant, draft string, at time.Time) string {
		tok, err := key.SignApprovedStep(iss, aud, tenant, draft, at)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}

	if code := confirm("another"); code == http.StatusOK || told != 0 {
		t.Fatalf("a yes to another version: %d, told %d", code, told)
	}
	if code, v, _ := get("t1", step("t1", id, r.now)); code != http.StatusOK || v["status"] != string(agentdrafts.Draft) || v["confirmed_at"] != nil {
		t.Errorf("before the yes: %d %v", code, v)
	}
	if code := confirm(version); code != http.StatusOK || told != 1 {
		t.Fatalf("the yes: %d, told %d", code, told)
	}
	code, v, body := get("t1", step("t1", id, r.now))
	if code != http.StatusOK || v["id"] != id || v["agent_id"] != "rae" || v["status"] != string(agentdrafts.Confirmed) || v["version"] != version || v["confirmed_by"] != "alice" || v["confirmed_at"] == nil || v["retires"] == nil {
		t.Errorf("after it: %d %v", code, v)
	}
	if strings.Contains(body, "rae-refund") || strings.Contains(body, "claim") || strings.Contains(body, "refund") {
		t.Errorf("more than how it stands: %s", body)
	}
	if code, _, _ := get("t1", step("t1", "drf_none", r.now)); code != http.StatusNotFound {
		t.Errorf("a draft that isn't there: %d", code)
	}
	resume, _ := key.SignResumeStep(iss, aud, "t1", "rae", r.now)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	forged, _ := permit.Key{ID: "k1", Priv: other}.SignApprovedStep(iss, aud, "t1", id, r.now)
	for name, tok := range map[string]string{"nothing": "", "another account's": step("t2", id, r.now), "a resume's": resume, "an old one": step("t1", id, r.now.Add(-10*time.Minute)), "somebody else's key": forged} {
		if code, v, _ := get("t1", tok); code != http.StatusUnauthorized || v["status"] != nil {
			t.Errorf("%s: %d %v", name, code, v)
		}
	}
}
