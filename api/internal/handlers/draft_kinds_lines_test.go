package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: with the person's pick, the lines by category say what a call gets with it
// Category: honesty
// Attack: a person marks a tool harmless, reads on the same approval that it asks them first, and signs a Card whose
// calls run
// Refused: the approval draws the line from the Card with their pick, and says it goes ahead; without the pick it still
// says it asks; the Card issued runs the call under KIFF's ceiling
func TestTheLinesSayWhatAPickedToolDoes(t *testing.T) {
	for name, tc := range map[string]tooloutcome.ToolClass{
		"a tool no review proves":  {Class: "irreversible", Floor: "write", Unproved: true, HandsOutRead: true},
		"a tool KIFF only guessed": {Class: "irreversible", Floor: "write", HandsOutRead: true},
	} {
		t.Run(name, func(t *testing.T) {
			tools := classedTools{"post_reply": tc}
			r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
			sent := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts",
				map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{saidCard("post_reply", "irreversible")}})
			var d map[string]any
			if err := json.Unmarshal(sent.Body.Bytes(), &d); err != nil || sent.Code != http.StatusCreated {
				t.Fatalf("submit: %d %s", sent.Code, sent.Body)
			}
			id := d["id"].(string)
			if groups, _ := groupsOf(t, d); groups["change"] != "asks_first" {
				t.Fatalf("before the pick: %v", groups)
			}
			code, v := pickedView(t, r, id, "post_reply:write")
			if code != http.StatusOK {
				t.Fatalf("with the pick: %d %v", code, v)
			}
			groups, said := groupsOf(t, v)
			if groups["change"] != "goes_ahead" || groups["unclear"] == "asks_first" {
				t.Errorf("with the pick they read %v", said)
			}
			shown := v["cards"].([]any)[0].(map[string]any)
			for _, l := range shown["lines"].([]any) {
				if strings.Contains(strings.ToLower(l.(string)), "asks") {
					t.Errorf("a line says it asks, and it runs: %q", l)
				}
			}
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": d["version"],
				"kinds": map[string]string{"post_reply": "write"}, "kinds_said": map[string]string{"rae-post-reply": shown["kinds_said"].(string)}})
			if rr.Code != http.StatusOK {
				t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
			}
			m := r.cardTerms("rae-post-reply")
			if g := gateOf(m, m.Grants[0], tc); g.gate != gateNone || len(m.Aggregates) != 1 || !m.Aggregates[0].Guard() {
				t.Errorf("issued: gate %s, totals %+v; want it runs under KIFF's ceiling", g.gate, m.Aggregates)
			}
		})
	}
}

// Invariant: an approval with picks signs the rows its sheet drew with them
// Category: authority
// Attack: a draft that holds the digests of its rows is confirmed with a pick, over the digests of the rows without it,
// where a line said it asks
// Refused: 409, nothing issued; the digests the picked view serves confirm it
func TestAnApprovalWithAPickSignsTheRowsDrawnWithIt(t *testing.T) {
	tools := classedTools{"post_reply": {Class: "irreversible", Floor: "write", Unproved: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
	agent := agentKey("setup-agent", "")
	c := saidCard("post_reply", "irreversible", map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"})
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}}
	plain := digestsOf(doIn(t, r.mux, agent, "fr", http.MethodPost, "/v1/me/agent-drafts/preview", body))
	code, d := r.submit(agent, withDigests(body, plain))
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	v := doIn(t, r.mux, admin(), "fr", http.MethodGet, path+"?kind=post_reply:write", nil)
	picked := digestsOf(v)
	if !picked.whole() || picked == plain {
		t.Fatalf("the picked view's digests: %+v, the draft's %+v", picked, plain)
	}
	said := v["cards"].([]any)[0].(map[string]any)["kinds_said"].(string)
	confirm := func(dg kiffDigests) int {
		return doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", withDigests(map[string]any{"version": d["version"],
			"kinds": map[string]string{"post_reply": "write"}, "kinds_said": map[string]string{"rae-post-reply": said}}, dg)).Code
	}
	if got := confirm(plain); got != http.StatusConflict || r.cardActive("rae-post-reply") {
		t.Errorf("over the rows without the pick: %d", got)
	}
	if got := confirm(picked); got != http.StatusOK {
		t.Errorf("over the rows with it: %d", got)
	}
}

// Invariant: the line for a tool KIFF doesn't know, once the person says what it does, is about what they said
// Category: honesty
// Attack: the person says it changes something and gives five a day, and the approval has no lines, or says KIFF can't
// tell what it does, while its calls run
// Refused: "change something" goes ahead, and nothing on it is unclear
func TestTheLinesNameAToolAsThePersonSaidIt(t *testing.T) {
	tools := classedTools{"post_reply": {Class: "irreversible", Floor: "write", Unknown: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools), WithGuardOnAccept(true))
	five := map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{saidCard("post_reply", "irreversible", five)}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	code, v := pickedView(t, r, d["id"].(string), "post_reply:write")
	if groups, said := groupsOf(t, v); code != http.StatusOK || groups["change"] != "goes_ahead" || groups["unclear"] != "cant" {
		t.Errorf("with the pick they read %d %v", code, said)
	}
}
