package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a change that Coach sends holds each call by what its owner asked for, and what was used already stays used
// Category: authority
// Attack: "two a day, not four" is signed as a change, and the day's count begins anew, or the tools nobody mentioned leave the
// Card, or one of them runs past the two on the other way in
// Refused: on the binaries KIFF ships, through the gateway, the permit's gate and the decision: with one used, one more goes and the
// next is held, on planque's grant and on a server that isn't a relay alike
func TestAChangeHoldsTheNextCall(t *testing.T) {
	r := newCallRig(t, 4, func(_ look, tool, _ map[string]any) {
		tool["title"] = strings.ReplaceAll(tool["name"].(string), "_", " ") // one tool on two servers: each has a title of its own
	},
		look{"GMAIL_SEARCH_PEOPLE", "search_people", `"query":{"type":"string"}`}, look{"ZENDESK_GET_TICKET_FOLLOWERS", "ticket_followers", `"ticket_id":{"type":"integer"}`})
	use := func(tool string) (bool, string) {
		if strings.HasPrefix(tool, "search_people") {
			return r.call(tool, map[string]any{"query": "Ada"})
		}
		return r.call(tool, map[string]any{"ticket_id": 42})
	}
	if sent, raw := use("search_people"); !sent {
		t.Fatalf("the first of the day: %s", raw)
	}
	coach := r.key(map[string]any{"label": "Coach", "agent_id": auth.SetupAgentID, "roles": []string{"setup_reader"}})
	var actions []any
	for _, a := range []string{"search_people", "search_people_verify", "ticket_followers", "ticket_followers_verify"} {
		actions = append(actions, map[string]any{"tool": a, "action": a})
	}
	change := map[string]any{"put": []any{map[string]any{"tool": "ticket_followers", "limits": []any{map[string]any{"of": "count", "most": 2, "window": "calendar_day", "past": "asks"}}}}}
	body := map[string]any{"agent_id": "agt_support", "label": "Support", "change": change, "actions": actions}
	code, shown := call(t, http.MethodPost, r.api+"/v1/me/agent-drafts/preview", r.owner, body) // the person's own session, as their app asks
	if code != http.StatusOK || shown["from"] == nil {
		t.Fatalf("the preview: %d %v", code, shown)
	}
	// Coach asks the same with its own key, before it shows the change and before it submits a new agent's rules.
	if code, asked := call(t, http.MethodPost, r.api+"/v1/me/agent-drafts/preview", coach, body); code != http.StatusOK || asked["from"] != shown["from"] {
		t.Fatalf("the preview, as Coach asks it: %d %v", code, asked)
	}
	if code, asked := call(t, http.MethodPost, r.api+"/v1/me/agent-drafts/preview", coach, map[string]any{"agent_id": "agt_new", "label": "New", "actions": actions[:1],
		"rules": []any{map[string]any{"tool": "search_people", "each_call": "asks"}}}); code != http.StatusOK || asked["stays"] != nil {
		t.Fatalf("a new agent's rules, as Coach asks them: %d %v", code, asked)
	}
	if code, kept := call(t, http.MethodGet, r.api+"/v1/me/agent-drafts", r.owner, nil); code != http.StatusOK || strings.Contains(fmt.Sprint(kept), "agt_new") {
		t.Fatalf("a preview was kept: %d %v", code, kept)
	}
	change["from"] = shown["from"]
	code, draft := call(t, http.MethodPost, r.api+"/v1/me/agent-drafts", coach, body)
	if code != http.StatusCreated {
		t.Fatalf("the draft: %d %v", code, draft)
	}
	at := "/v1/me/agent-drafts/" + draft["id"].(string)
	code, marked := approved(t, r.api, r.owner, r.tenant, at+"/complete", map[string]any{"version": draft["version"], "suggested": []any{}})
	if code != http.StatusOK {
		t.Fatalf("complete: %d %v", code, marked)
	}
	if code, out := approved(t, r.api, r.owner, r.tenant, at+"/confirm", map[string]any{"version": marked["version"]}); code != http.StatusOK {
		t.Fatalf("the yes: %d %v", code, out)
	}
	if sent, raw := use("ticket_followers_verify"); !sent {
		t.Errorf("the second of the day: %s", raw)
	}
	for _, tool := range []string{"ticket_followers", "ticket_followers_verify", "search_people", "search_people_verify"} {
		if sent, raw := use(tool); sent {
			t.Errorf("a third of the day, %s: %s", tool, raw)
		}
	}
}
