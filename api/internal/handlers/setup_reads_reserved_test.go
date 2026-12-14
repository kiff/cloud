package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

// Setup's read Card is KIFF's own: only POST /v1/me/setup-reads writes it, on
// the owner's approve, so its revisions say what that approve was. Every other
// route that writes, moves or changes a Card refuses its id, whoever signs: a
// draft (made by an agent or by the owner), the general issue route, extra
// room, a move and a change of holders. A Card under any other id is untouched.
// Category: authority
// Attack: Setup's read Card re-issued, with the same reads, by a route that takes the device key or a window tap, so its newest revision looks like the owner's re-ask approve
func TestSetupsReadCardIsWrittenOnlyByTheSetupReadsRoute(t *testing.T) {
	r := newDraftRig(t)
	reserved := SetupReadsCardID("grt_1")
	refused := func(what string, code int, body []byte) {
		t.Helper()
		var out map[string]any
		_ = json.Unmarshal(body, &out)
		if msg, _ := out["error"].(string); code != http.StatusForbidden || !strings.HasSuffix(msg, errSetupReadsReserved) {
			t.Errorf("%s: %d %s, want 403 %q", what, code, body, errSetupReadsReserved)
		}
	}

	// A draft, from an agent's key or the owner's session.
	for name, id := range map[string]auth.Identity{"an agent's draft": agentKey("setup-agent", ""), "the owner's draft": admin()} {
		code, out := r.submit(id, map[string]any{"agent_id": "rae", "cards": []any{card(reserved, "rae")}})
		raw, _ := json.Marshal(out)
		refused(name, code, raw)
	}
	if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{card("rae-refund", "rae")}}); code != http.StatusCreated {
		t.Fatalf("a draft under another id: %d %v", code, out)
	}

	// The general issue route, signed or not.
	rec := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card(reserved, "rae"))
	refused("POST /v1/me/mandates", rec.Code, rec.Body.Bytes())

	// A move, a change of holders and extra room on it.
	for what, req := range map[string]struct {
		method, path string
		body         any
	}{
		"a move":              {http.MethodPost, "/v1/me/mandates/" + reserved + "/move", map[string]any{"subject": "rae"}},
		"a change of holders": {http.MethodPut, "/v1/me/mandates/" + reserved + "/holders", map[string]any{"subjects": []string{"rae", "bo"}, "expected": []string{"rae"}}},
		"extra room":          {http.MethodPost, "/v1/me/mandates/" + reserved + "/extra-room", map[string]any{"quantity": "sum(amount_cents)", "amount": 100}},
	} {
		rec := doApproved(t, r.mux, admin(), req.method, req.path, req.body)
		refused(what, rec.Code, rec.Body.Bytes())
	}
}
