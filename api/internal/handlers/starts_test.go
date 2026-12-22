package handlers

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/starts"
)

// Invariant: a new taf waits from the draft its person signs, before anything is issued, and only for them to start
// Category: authority
// Attack: the draft is confirmed at the version without the wait; the taf's key, Coach's, an account's or a view-only session
// starts it; a draft for a taf at work, or for Coach, makes it wait; the same taf is made to wait again once started
// Refused: each; its person's own session starts it, and starting it again changes nothing
func TestATafWaitsFromItsDraftUntilItsPersonStartsIt(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newDraftRig(t, WithMandatesStarts(store))
	NewAgentsHandler(agents.NewMemoryStore(), WithAgentsStarts(store)).Register(r.mux)
	setup := agentKey(auth.SetupAgentID, "")
	waiting := func(agent string) map[string]any {
		return map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{card(agent+"-refund", agent)}, "waits_for_start": true}
	}
	waits := func() bool { w, _ := store.Waits(t.Context(), "t1", "rae"); return w }
	start := func(id auth.Identity, agent string) int {
		return do(t, r.mux, id, http.MethodPost, "/v1/me/agents/"+agent+"/start", nil).Code
	}

	code, d := r.submit(setup, waiting("rae"))
	if code != http.StatusCreated || d["waits_for_start"] != true {
		t.Fatalf("the draft: %d %v", code, d)
	}
	plain := waiting("rae")
	delete(plain, "waits_for_start")
	_, same := r.submit(setup, plain)
	if same["version"] == d["version"] || same["waits_for_start"] != nil {
		t.Errorf("the wait isn't in what they sign: %v", same["version"])
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string) + "/confirm"
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path, map[string]any{"version": same["version"]}); rr.Code == http.StatusOK || waits() {
		t.Fatalf("confirmed at the version without the wait: %d", rr.Code)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path, map[string]any{"version": d["version"]}); rr.Code != http.StatusOK || !waits() || !r.cardActive("rae-refund") {
		t.Fatalf("confirmed: %d %s, waits %v", rr.Code, rr.Body, waits())
	}

	viewOnly := admin()
	viewOnly.ApprovalMode = auth.ApprovalModeView
	account := auth.Identity{Subject: "k", Tenant: "t1", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"admin"}}
	for name, id := range map[string]auth.Identity{"the taf's own key": agentKey("rae", ""), "Coach's key": setup, "an account key": account, "a view-only session": viewOnly} {
		if code := start(id, "rae"); code != http.StatusForbidden || !waits() {
			t.Errorf("%s starts it: %d, waits %v", name, code, waits())
		}
	}
	if code := start(admin(), "nobody"); code != http.StatusNotFound {
		t.Errorf("one that never waited: %d", code)
	}
	for range 2 {
		if code := start(admin(), "rae"); code != http.StatusOK || waits() {
			t.Fatalf("its person: %d, waits %v", code, waits())
		}
	}

	// A draft never stops a taf at work: one that holds Cards, Coach, or one that held a key and holds no Card now.
	again := waiting("rae")
	again["cards"] = []any{card("rae-more", "rae")}
	if code, out := r.submit(setup, again); code != http.StatusConflict {
		t.Errorf("a taf at work: %d %v", code, out)
	}
	if code, out := r.submit(setup, map[string]any{"agent_id": auth.SetupAgentID, "label": "Coach", "cards": []any{}, "no_tools": true, "waits_for_start": true}); code != http.StatusConflict {
		t.Errorf("Coach: %d %v", code, out)
	}
	r.mintFrom("old")
	if status, msg := r.h.waitFor(t.Context(), "t1", "old"); status != http.StatusConflict {
		t.Errorf("one that held a key: %d %s", status, msg)
	}
	if w, _ := store.Waits(t.Context(), "t1", "old"); w || waits() {
		t.Error("a taf at work waits")
	}
}

// Invariant: a draft that says its taf waits is never made or confirmed where KIFF can't keep the wait
// Category: authority
// Attack: the wait is dropped because KIFF has nowhere to keep it, and the new taf runs
// Refused: the confirmation is refused and nothing is issued
func TestAWaitKIFFCantKeepMakesNoTaf(t *testing.T) {
	r := newDraftRig(t)
	_, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}, "waits_for_start": true})
	id, _ := d["id"].(string)
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": d["version"]})
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if rr.Code != http.StatusServiceUnavailable || r.cardActive("rae-refund") {
		t.Errorf("%d %v, its Card in force: %v", rr.Code, out, r.cardActive("rae-refund"))
	}
}
