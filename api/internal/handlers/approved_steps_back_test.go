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
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a yes that came to nothing leaves nothing in force, and one that an agent works under can't be given back
// Category: authority
// Attack: a step for another draft or account, an old one, a resume's or a forged one ends Cards; a working agent's Cards, or Cards
// that a draft only changed, go by a step; a yes given back is claimed after all
// Refused: each such step with 401 and nothing moved; a claimed draft and a revision with 409; the claim after a give-back
func TestAYesThatMadeNothingIsGivenBack(t *testing.T) {
	const iss, aud = "https://api.kiff.dev", "https://tafs.example/v1/kiff-yes"
	r := newDraftRig(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	mux := http.NewServeMux()
	steps := ApprovedSteps{Drafts: r.h.drafts, Cards: r.store, AgentKeys: r.keys, Iss: iss, Keys: []permit.PublicKey{key.Public()}, Now: func() time.Time { return r.now }}
	mux.Handle("GET "+ApprovedStepsPath, steps)
	mux.Handle("DELETE "+ApprovedStepsPath, steps)
	send := func(method, tenant, token string) (int, map[string]any) {
		req := httptest.NewRequest(method, "/v1/approved-steps/"+tenant, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var v map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return rec.Code, v
	}
	step := func(tenant, draft string, at time.Time) string {
		tok, err := key.SignApprovedStep(iss, aud, tenant, draft, at)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	drafted := func(agent, cardID string) (id, version, secret string) {
		t.Helper()
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": agent, "label": agent, "cards": []any{card(cardID, agent)}})
		if code != http.StatusCreated {
			t.Fatalf("drafted for %s: %d %v", agent, code, d)
		}
		// A new agent's draft comes with what its key is claimed by: without it that agent could never be made.
		if secret = jsonStr(d["claim_secret"]); !strings.HasPrefix(secret, "kiff_claim_") || d["revision"] == true {
			t.Fatalf("drafted for %s as an agent that's there: revision %v, a claim secret %v", agent, d["revision"], secret != "")
		}
		return jsonStr(d["id"]), jsonStr(d["version"]), secret
	}
	yes := func(id, version string) {
		t.Helper()
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]string{"version": version}); rr.Code != http.StatusOK {
			t.Fatalf("the yes: %d %s", rr.Code, rr.Body)
		}
	}

	r.startRae() // another agent's Card, in use
	id, version, secret := drafted("mia", "mia-refund")
	if code, _ := send(http.MethodDelete, "t1", step("t1", id, r.now)); code != http.StatusConflict || r.status(id) != agentdrafts.Draft {
		t.Errorf("nobody said yes yet: %d, %s", code, r.status(id))
	}
	yes(id, version)
	if !r.cardActive("mia-refund") {
		t.Fatal("the yes put no Card in force")
	}

	resume, _ := key.SignResumeStep(iss, aud, "t1", "mia", r.now)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	forged, _ := permit.Key{ID: "k1", Priv: other}.SignApprovedStep(iss, aud, "t1", id, r.now)
	for name, tok := range map[string]string{"no step": "", "another account's": step("t2", id, r.now), "a resume's": resume, "an old one": step("t1", id, r.now.Add(-10*time.Minute)), "a forged one": forged} {
		if code, _ := send(http.MethodDelete, "t1", tok); code != http.StatusUnauthorized || !r.cardActive("mia-refund") || r.status(id) != agentdrafts.Confirmed {
			t.Errorf("%s: %d, the Card active %v, the draft %s", name, code, r.cardActive("mia-refund"), r.status(id))
		}
	}
	if code, _ := send(http.MethodDelete, "t1", step("t1", "drf_none", r.now)); code != http.StatusNotFound || !r.cardActive("mia-refund") {
		t.Errorf("another draft's: %d", code)
	}

	for range 2 { // sent again, it's the same answer
		if code, v := send(http.MethodDelete, "t1", step("t1", id, r.now)); code != http.StatusNoContent || r.cardActive("mia-refund") || r.status(id) != agentdrafts.Discarded {
			t.Fatalf("given back: %d %v, the Card active %v, the draft %s", code, v, r.cardActive("mia-refund"), r.status(id))
		}
	}
	if !r.cardActive("rae-refund") || r.used("rae-refund") != 10000 {
		t.Error("another agent's Card moved with it")
	}
	if d, err := r.drafts.Get(t.Context(), "t1", id); err != nil || d.WithdrawnBy != agentdrafts.YesGivenBack || d.WithdrawnAt == nil {
		t.Errorf("its record: by %q at %v, %v", d.WithdrawnBy, d.WithdrawnAt, err)
	}
	if code, out := r.claim(id, secret); code == http.StatusOK || out["key"] != nil {
		t.Errorf("claimed after it was given back: %d %v", code, out)
	}
	if code, v := send(http.MethodGet, "t1", step("t1", id, r.now)); code != http.StatusOK || v["status"] != string(agentdrafts.Discarded) {
		t.Errorf("read after it: %d %v", code, v)
	}

	// The same again is asked and signed anew; once its agent has its key, that yes stands.
	id, version, secret = drafted("mia", "mia-refund-2")
	yes(id, version)
	if code, out := r.claim(id, secret); code != http.StatusOK {
		t.Fatalf("claimed: %d %v", code, out)
	}
	if code, v := send(http.MethodDelete, "t1", step("t1", id, r.now)); code != http.StatusConflict || v["code"] != "draft_stands" || !r.cardActive("mia-refund-2") || r.status(id) != agentdrafts.Claimed {
		t.Errorf("a working agent's: %d %v, the Card active %v, the draft %s", code, v, r.cardActive("mia-refund-2"), r.status(id))
	}

	// An agent that works with no tools has its key from before the draft that gives it its first Cards: that yes stands too.
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "leo", "label": "leo", "no_tools": true})
	if code != http.StatusCreated {
		t.Fatalf("with no tools: %d %v", code, d)
	}
	yes(jsonStr(d["id"]), jsonStr(d["version"]))
	if code, out := r.claim(jsonStr(d["id"]), jsonStr(d["claim_secret"])); code != http.StatusOK {
		t.Fatalf("claimed with no tools: %d %v", code, out)
	}
	code, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "leo", "label": "leo", "cards": []any{card("leo-refund", "leo")}})
	if code != http.StatusCreated {
		t.Fatalf("its first Card: %d %v", code, d)
	}
	yes(jsonStr(d["id"]), jsonStr(d["version"]))
	if code, v := send(http.MethodDelete, "t1", step("t1", jsonStr(d["id"]), r.now)); code != http.StatusConflict || v["code"] != "draft_stands" || !r.cardActive("leo-refund") {
		t.Errorf("an agent at work with no tools: %d %v, the Card active %v", code, v, r.cardActive("leo-refund"))
	}

	// A draft that changes the Cards of an agent at work is another revision to undo, never a give-back.
	wider := card("rae-refund", "rae")
	wider["aggregates"] = []map[string]any{{"quantity": "sum(amount_cents)", "limit": 300000, "window": "calendar_day"}}
	code, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{wider}})
	if code != http.StatusCreated {
		t.Fatalf("a revision: %d %v", code, d)
	}
	yes(jsonStr(d["id"]), jsonStr(d["version"]))
	if code, v := send(http.MethodDelete, "t1", step("t1", jsonStr(d["id"]), r.now)); code != http.StatusConflict || v["code"] != "draft_stands" || !r.cardActive("rae-refund") {
		t.Errorf("a revision's: %d %v, the Card active %v", code, v, r.cardActive("rae-refund"))
	}
}

// Invariant: a yes given back leaves its rules to be signed again
// Category: truth
// Attack: a yes made nothing, and the draft put right has the same rules, so it's answered that there's nothing to sign, and nobody
// can ever say yes to it
// Refused: nothing: the same rules are drafted as Cards once more, and signed
func TestTheSameRulesAreSignedAgainAfterAYesIsGivenBack(t *testing.T) {
	const iss, aud = "https://api.kiff.dev", "https://tafs.example/v1/kiff-yes"
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"read_charge":  tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := permit.Key{ID: "k1", Priv: priv}
	steps := ApprovedSteps{Drafts: r.h.drafts, Cards: r.store, AgentKeys: r.keys, Iss: iss, Keys: []permit.PublicKey{key.Public()}, Now: func() time.Time { return r.now }}
	mux := http.NewServeMux()
	mux.Handle("DELETE "+ApprovedStepsPath, steps)
	sign := func() (int, map[string]any) {
		t.Helper()
		body := map[string]any{"agent_id": "mia", "label": "Mia",
			"rules":   []any{map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "asks"}},
			"actions": []any{map[string]any{"tool": "read_charge", "action": "read_charge"}, map[string]any{"tool": "post_message", "action": "post_message"}}}
		send := func(path string) (int, map[string]any) {
			rr := doApproved(t, r.mux, admin(), http.MethodPost, path, body)
			var out map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &out)
			return rr.Code, out
		}
		code, shown := send("/v1/me/agent-drafts/preview")
		if code != http.StatusOK {
			return code, shown
		}
		body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
		return send("/v1/me/agent-drafts")
	}
	code, first := sign()
	if code != http.StatusCreated || first["status"] != "confirmed" || count(first["cards"]) == 0 {
		t.Fatalf("the yes: %d %v", code, first)
	}
	if code, out := sign(); code != http.StatusConflict || out["error"] != errNothingToSign {
		t.Fatalf("the same rules while that yes stands: %d %v", code, out)
	}
	tok, err := key.SignApprovedStep(iss, aud, "t1", jsonStr(first["id"]), r.now)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/v1/approved-steps/t1", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || len(r.anyCardActive()) != 0 {
		t.Fatalf("given back: %d %s, in force %v", rec.Code, rec.Body, r.anyCardActive())
	}
	if code, out := sign(); code != http.StatusCreated || out["status"] != "confirmed" || count(out["cards"]) != count(first["cards"]) || len(r.anyCardActive()) != count(first["cards"]) {
		t.Errorf("signed again: %d %v, in force %v", code, out, r.anyCardActive())
	}
}
