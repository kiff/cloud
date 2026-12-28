package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: what an owner says of a tool goes on the Card by their own yes alone, of the tool they read, with KIFF's stop beside it
// Category: authority
// Attack: a drafter writes it for them; it's given with no kind, for a tool whose digest isn't there, by a tap in place of the approval
// key, or read of one tool and signed of another
// Refused: each is, and nothing is issued; the preview says what the yes will sign, and the confirm signs that
func TestTheOwnersWholeWordIsPickedInTheOneYes(t *testing.T) {
	of := "sha256:" + strings.Repeat("c3", 32)
	tools := classedTools{"refund": tooloutcome.ToolClass{Class: "irreversible", Unknown: true, Floor: "irreversible", SaidOf: of, HandsOutRead: true}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	id, version := d["id"].(string), d["version"].(string)
	theirs := card("rae-other", "rae")
	g := theirs["grants"].([]map[string]any)[0]
	g["kind"], g["kind_from"], g["said_of"] = "write", "person", of
	theirs["aggregates"] = append(theirs["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
	if code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{theirs}}); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "only its owner says") {
		t.Fatalf("a drafter says it for them: %d %v", code, out)
	}
	view := func(query string) (int, map[string]any) {
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id+query, nil)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	grant := func(v map[string]any) map[string]any {
		return jsonObjects(v["cards"].([]any)[0].(map[string]any)["grants"])[0]
	}
	if _, v := view(""); grant(v)["may_say_alone"] != true || grant(v)["said_of"] != nil {
		t.Fatalf("the tool isn't offered as theirs to say: %v", grant(v))
	}
	// A kind of write alone is below what KIFF lets them sign of a verb it doesn't know.
	if code, v := view("?kind=refund:write&alone=refund"); code != http.StatusOK || grant(v)["said_of"] != of || grant(v)["said_stands"] != true || grant(v)["gate"] != "none" {
		t.Fatalf("the preview with their word: %d %v", code, v)
	}
	_, v := view("?kind=refund:write&alone=refund")
	shown := v["cards"].([]any)[0].(map[string]any)
	said, _ := shown["kinds_said"].(string)
	stop := false
	for _, a := range jsonObjects(shown["aggregates"]) {
		stop = stop || a["origin"] == "guard"
	}
	if said == "" || !stop {
		t.Fatalf("the preview says kinds_said %q, and shows KIFF's stop: %v", said, stop)
	}
	confirm := func(as func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int, body map[string]any) int {
		t.Helper()
		body["version"] = version
		return as(t, r.mux, id, body)
	}
	key := func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int {
		return doApproved(t, h, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body).Code
	}
	tap := func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int {
		return do(t, h, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body).Code
	}
	kinds, read := map[string]string{"refund": "write"}, map[string]string{"rae-refund": said}
	for name, c := range map[string]struct {
		as   func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int
		body map[string]any
	}{
		"their kind with no word on who sees it": {key, map[string]any{"kinds": kinds, "kinds_said": read}},
		"the word with no kind":                  {key, map[string]any{"alone": []string{"refund"}}},
		"the word beside another kind":           {key, map[string]any{"kinds": map[string]string{"refund": "irreversible"}, "alone": []string{"refund"}, "kinds_said": read}},
		"a tool the draft doesn't have":          {key, map[string]any{"kinds": map[string]string{"other": "write"}, "alone": []string{"other"}, "kinds_said": read}},
		"with no digest of the lines read":       {key, map[string]any{"kinds": kinds, "alone": []string{"refund"}}},
		"by a tap":                               {tap, map[string]any{"kinds": kinds, "alone": []string{"refund"}, "kinds_said": read}},
	} {
		if code := confirm(c.as, c.body); code < 400 {
			t.Fatalf("%s: %d, want it refused", name, code)
		}
	}
	changed := tools["refund"]
	changed.SaidOf = "sha256:" + strings.Repeat("d4", 32)
	tools["refund"] = changed
	yes := map[string]any{"kinds": kinds, "alone": []string{"refund"}, "kinds_said": read}
	if code := confirm(key, yes); code != http.StatusConflict {
		t.Fatalf("read of one tool and signed of another: %d, want 409", code)
	}
	changed.SaidOf = of
	tools["refund"] = changed
	if code := confirm(key, yes); code != http.StatusOK {
		t.Fatalf("the yes: %d", code)
	}
	m := r.cardTerms("rae-refund")
	if g := m.Grants[0]; g.SaidOf != of || g.Kind != "write" || g.KindFrom != "person" || !m.StopsEveryTry() {
		t.Errorf("the issued Card: %+v, stops every try %v", g, m.StopsEveryTry())
	}
	// What they signed is carried by the next change of that agent's Card, and by no other draft.
	again := func(agent, id, of string) (int, map[string]any) {
		c := card(id, agent)
		g := c["grants"].([]map[string]any)[0]
		g["kind"], g["kind_from"], g["said_of"] = "write", "person", of
		c["aggregates"] = append(c["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
		return r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{c}})
	}
	if code, out := again("rae", "rae-refund", of); code != http.StatusCreated {
		t.Errorf("a change of the Card they said it on: %d %v", code, out)
	}
	if code, _ := again("rae", "rae-refund", "sha256:"+strings.Repeat("d4", 32)); code != http.StatusBadRequest {
		t.Errorf("a change that says it of another tool: %d", code)
	}
	if code, _ := again("kai", "kai-refund", of); code != http.StatusBadRequest {
		t.Errorf("another agent's draft says it: %d", code)
	}
	// A tool that something else speaks for has none to give.
	changed.SaidOf = ""
	tools["refund"] = changed
	if code, _ := view("?kind=refund:write&alone=refund"); code < 400 {
		t.Errorf("a word on a tool KIFF knows is shown: %d", code)
	}
}
