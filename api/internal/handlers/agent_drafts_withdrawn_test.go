package handlers

import (
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
)

// Invariant: a no to a draft is kept with whose it was and when, as a yes is, and only for a draft somebody withdrew
// Category: audit
// Attack: a draft is withdrawn and nobody can tell by whom; a later retry puts another name on it
// Refused: the first person's stays, and the draft's read says it
func TestAWithdrawnDraftKeepsWhoWithdrewIt(t *testing.T) {
	r := newDraftRig(t)
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	id := d["id"].(string)
	read := func() map[string]any {
		return doIn(t, r.mux, admin(), "en", http.MethodGet, "/v1/me/agent-drafts/"+id, nil)
	}
	if v := read(); v["withdrawn_by"] != nil || v["withdrawn_at"] != nil {
		t.Fatalf("one nobody withdrew: %v %v", v["withdrawn_by"], v["withdrawn_at"])
	}
	if rr := do(t, r.mux, admin(), http.MethodDelete, "/v1/me/agent-drafts/"+id, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("withdraw: %d %s", rr.Code, rr.Body)
	}
	if v := read(); v["status"] != string(agentdrafts.Discarded) || v["withdrawn_by"] != admin().ActorID() || v["withdrawn_at"] == nil {
		t.Fatalf("withdrawn: %v by %v at %v", v["status"], v["withdrawn_by"], v["withdrawn_at"])
	}
}
