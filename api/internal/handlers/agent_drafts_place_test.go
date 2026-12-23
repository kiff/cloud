package handlers

import (
	"net/http"
	"testing"
)

// No draft takes another's place: a submit or a preview that names one is refused, whoever sends it, and the waiting
// draft stays as it was, with its key still its own agent's to claim once its owner confirms it.
func TestNoDraftTakesAnothersPlace(t *testing.T) {
	r := newDraftRig(t)
	code, waiting := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-coach", "rae")}})
	secret, _ := waiting["claim_secret"].(string)
	if code != http.StatusCreated || secret == "" {
		t.Fatalf("the waiting draft: %d %v", code, waiting)
	}
	other := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-other", "rae")},
		"replaces": map[string]any{"draft": waiting["id"], "version": waiting["version"]}}
	if code, out := r.submit(admin(), other); code != http.StatusBadRequest || r.cardActive("rae-other") {
		t.Errorf("a draft that names another's place: %d %v", code, out)
	}
	if rec := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", other); rec.Code != http.StatusBadRequest {
		t.Errorf("its preview: %d %s", rec.Code, rec.Body)
	}
	id := waiting["id"].(string)
	if rec := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": waiting["version"]}); rec.Code != http.StatusOK {
		t.Fatalf("the waiting draft's confirm: %d %s", rec.Code, rec.Body)
	}
	if code, out := r.claim(id, secret); code != http.StatusOK || out["agent_id"] != "rae" {
		t.Fatalf("its claim: %d %v", code, out)
	}
}
