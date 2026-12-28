package handlers

import (
	"net/http"
	"testing"
)

// Invariant: what one draft read of the account's tools is never kept for the next
// Category: correctness
// Attack: Coach asks for a second taf's look before its tool is known, and KIFF goes on refusing it once it is
// Refused: the next request reads the account anew, and the look is drafted from Coach's rules, for a taf of its own
func TestAToolThatCameSinceTheLastDraftIsKnownToTheNext(t *testing.T) {
	r := newChangeRig(t)
	look := map[string]any{"agent_id": "kai", "label": "Kai", "actions": []any{map[string]any{"tool": "read_charge", "on": "Shop", "action": "read_charge"}},
		"rules": []any{map[string]any{"tool": "read_charge", "each_call": "runs"}}}
	coach := agentKey("setup-agent", "")
	known := r.tools["read_charge"]
	delete(r.tools, "read_charge")
	if code, out := r.post(coach, "/v1/me/agent-drafts/preview", look); code != http.StatusUnprocessableEntity {
		t.Errorf("before its tool is known: %d %v", code, out)
	}
	r.tools["read_charge"] = known
	if code, out := r.post(coach, "/v1/me/agent-drafts/preview", look); code != http.StatusOK || out["revision"] == true {
		t.Errorf("the preview, once its tool is known: %d %v", code, out)
	}
	if code, out := r.post(coach, "/v1/me/agent-drafts", look); code != http.StatusCreated || len(jsonObjects(out["cards"])) != 1 || jsonStr(jsonObjects(jsonObjects(out["cards"])[0]["grants"])[0]["tool_class"]) != known.Class {
		t.Errorf("its draft: %d %v", code, out)
	}
}
