package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: with the person's pick, what they read is what a call gets: it asks each time with no number of theirs, and
// goes ahead within one
// Category: honesty
// Attack: a person marks a tool that posts harmless, with no number, and it posts all day where others read it; or they
// give it five a day and read that it asks
// Refused: with no number the approval says it asks, on its line and on the Card's, and the Card issued asks each call,
// KIFF's ceiling or not; with five a day both say it goes ahead, and it runs
func TestTheLinesSayWhatAPickedToolDoes(t *testing.T) {
	five := map[string]any{"quantity": "count", "limit": 5, "window": "calendar_day"}
	const asks, runs = "It asks you each time.", "It runs on its own, for this job."
	for name, row := range map[string]struct {
		tc     tooloutcome.ToolClass
		totals []map[string]any
		group  string
		line   string
		gate   string
	}{
		"no review proves it, no number":   {tooloutcome.ToolClass{Class: "irreversible", Floor: "write", Unproved: true, HandsOutRead: true}, nil, "asks_first", asks, gateAsks},
		"KIFF only guessed it, no number":  {tooloutcome.ToolClass{Class: "irreversible", Floor: "write", HandsOutRead: true}, nil, "asks_first", asks, gateAsks},
		"no review proves it, five a day":  {tooloutcome.ToolClass{Class: "irreversible", Floor: "write", Unproved: true, HandsOutRead: true}, []map[string]any{five}, "goes_ahead", runs, gateNone},
		"KIFF only guessed it, five a day": {tooloutcome.ToolClass{Class: "irreversible", Floor: "write", HandsOutRead: true}, []map[string]any{five}, "goes_ahead", runs, gateNone},
	} {
		t.Run(name, func(t *testing.T) {
			tools := classedTools{"post_reply": row.tc}
			r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools))
			sent := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts",
				map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{saidCard("post_reply", "irreversible", row.totals...)}})
			var d map[string]any
			if err := json.Unmarshal(sent.Body.Bytes(), &d); err != nil || sent.Code != http.StatusCreated {
				t.Fatalf("submit: %d %s", sent.Code, sent.Body)
			}
			id := d["id"].(string)
			code, v := pickedView(t, r, id, "post_reply:write")
			if code != http.StatusOK {
				t.Fatalf("with the pick: %d %v", code, v)
			}
			if groups, said := groupsOf(t, v); groups["change"] != row.group || groups["unclear"] == "asks_first" {
				t.Errorf("with the pick they read %v, want %s", said, row.group)
			}
			shown := v["cards"].([]any)[0].(map[string]any)
			if lines := fmt.Sprint(shown["lines"]); !strings.Contains(lines, row.line) {
				t.Errorf("the Card's lines %s, want %q", lines, row.line)
			}
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": d["version"],
				"kinds": map[string]string{"post_reply": "write"}, "kinds_said": map[string]string{"rae-post-reply": shown["kinds_said"].(string)}})
			if rr.Code != http.StatusOK {
				t.Fatalf("confirm: %d %s", rr.Code, rr.Body)
			}
			m := r.cardTerms("rae-post-reply")
			if g := gateOf(m, m.Grants[0], row.tc); g.gate != row.gate || len(m.Aggregates) != 1 || m.Aggregates[0].Guard() != (row.totals == nil) {
				t.Errorf("issued: gate %s, totals %+v; want %s", g.gate, m.Aggregates, row.gate)
			}
		})
	}
}

// Invariant: the line for a tool KIFF doesn't know, once the person says what it does, is about what they said
// Category: honesty
// Attack: the person says it changes something and gives five a day, and the approval has no lines, or says KIFF can't
// tell what it does, while its calls run
// Refused: "change something" goes ahead, and nothing on it is unclear
func TestTheLinesNameAToolAsThePersonSaidIt(t *testing.T) {
	tools := classedTools{"post_reply": {Class: "irreversible", Floor: "write", Unknown: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: replyYAML}, WithMandatesToolTitles(tools))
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
