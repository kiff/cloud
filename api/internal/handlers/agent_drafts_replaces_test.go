package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The Cards tafs cloud built from the rules the owner agreed take the place of the asking agent's waiting draft
// (replaces, inside the signed body): confirmed at once by the owner who may confirm, with no claim secret of their own,
// the waiting draft served as replaced by them, and the asking agent's claim on its own draft's id taking the key from
// them, once. An agent's key, a stale version and a second replace are refused, and the preview takes the field too.
func TestABuiltDraftReplacesTheWaitingOneAndInheritsItsClaim(t *testing.T) {
	r := newDraftRig(t)
	code, coach := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-coach", "rae")}})
	secret, _ := coach["claim_secret"].(string)
	if code != http.StatusCreated || coach["status"] != "draft" || secret == "" {
		t.Fatalf("the asking agent's draft: %d %v", code, coach)
	}
	replaces := map[string]any{"draft": coach["id"], "version": coach["version"]}
	built := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-built", "rae")}, "replaces": replaces}

	var preview map[string]any
	rec := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", built)
	_ = json.Unmarshal(rec.Body.Bytes(), &preview)
	if rec.Code != http.StatusOK {
		t.Fatalf("the preview with replaces: %d %s", rec.Code, rec.Body)
	}
	if code, out := r.submit(agentKey("setup-agent", ""), built); code != http.StatusForbidden {
		t.Errorf("an agent's key replacing a draft: %d %v", code, out)
	}
	stale := map[string]any{"agent_id": "rae", "cards": []any{card("rae-stale", "rae")}, "replaces": map[string]any{"draft": coach["id"], "version": "v-old"}}
	if code, out := r.submit(admin(), stale); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Errorf("a stale version: %d %v", code, out)
	}

	code, nw := r.submit(admin(), built)
	if code != http.StatusCreated || nw["status"] != "confirmed" || nw["claim_secret"] != nil || nw["sealed_claim"] != nil || !r.cardActive("rae-built") {
		t.Fatalf("the built draft: %d %v", code, nw)
	}
	if rp, _ := nw["replaces"].(map[string]any); rp["draft"] != coach["id"] || rp["version"] != coach["version"] {
		t.Errorf("the built draft's replaces: %v", nw["replaces"])
	}
	var old map[string]any
	rec = do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+coach["id"].(string), nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &old)
	if old["status"] != "replaced" || old["replaced_by"] != nw["id"] {
		t.Errorf("the asking agent's draft after: %v", old)
	}
	again := map[string]any{"agent_id": "rae", "cards": []any{card("rae-again", "rae")}, "replaces": replaces}
	if code, out := r.submit(admin(), again); code != http.StatusConflict {
		t.Errorf("a second replace: %d %v", code, out)
	}
	if code, out := r.claim(coach["id"].(string), secret); code != http.StatusOK || out["agent_id"] != "rae" {
		t.Fatalf("the claim on the asking agent's draft: %d %v", code, out)
	}
	if code, _ := r.claim(coach["id"].(string), secret); code == http.StatusOK {
		t.Errorf("a second claim went through")
	}
}
