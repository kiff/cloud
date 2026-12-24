package handlers

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
)

// theAgents are t1's: Billing and Stock at work, one that ended and one nobody named; and another account's Billing.
func theAgents(t *testing.T) *agents.MemoryStore {
	t.Helper()
	made := agents.NewMemoryStore()
	for _, a := range []agents.Agent{{TenantID: "t1", ID: "billing-1", Name: "Billing"}, {TenantID: "t1", ID: "stock-1", Name: "Stock"}, {TenantID: "t1", ID: "post-1", Name: "Post"},
		{TenantID: "t1", ID: "old-1", Name: "Billing"}, {TenantID: "t1", ID: "plain-1"}, {TenantID: "t1", ID: "marks-1", Name: "\"»"}, {TenantID: "t2", ID: "billing-2", Name: "Billing"}} {
		if err := made.Ensure(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	if err := made.Archive(t.Context(), "t1", "old-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	return made
}

func handing(to ...map[string]any) map[string]any {
	return map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}, "hands_to": to}
}

func lastLine(d map[string]any) map[string]any {
	lines, _ := d["category_lines"].([]any)
	if len(lines) == 0 {
		return nil
	}
	l, _ := lines[len(lines)-1].(map[string]any)
	return l
}

// Invariant: who gets an agent's work is read above the yes, by KIFF's name for them, and is in what's signed
// Category: truth
// Attack: the draft calls the other agent by a name it hasn't; the hand-off is dropped or changed under the same version
// Refused: the name is the account's own, the version is another with and without it, and an older version confirms nothing
func TestAHandOffIsReadAndSigned(t *testing.T) {
	r := newDraftRig(t, WithMandatesAgents(theAgents(t)))
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), handing(map[string]any{"agent_id": "billing-1", "name": "Your bank", "what": "result"}))
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	to, _ := d["hands_to"].([]any)
	if len(to) != 1 {
		t.Fatalf("hands_to: %v", d["hands_to"])
	}
	if one := to[0].(map[string]any); one["agent_id"] != "billing-1" || one["name"] != "Billing" || one["what"] != "result" || one["checked_by"] != "runtime" {
		t.Errorf("served as %v", one)
	}
	if l := lastLine(d); l["category"] != "hands_to" || l["group"] != "goes_ahead" || l["words"] != `When it's done, it hands its result to "Billing", which acts under its own Card.` {
		t.Errorf("read as %v", l)
	}
	versions := []any{d["version"]}
	for _, to := range [][]map[string]any{nil, {{"agent_id": "stock-1", "what": "result"}}, {{"agent_id": "billing-1", "what": "result"}, {"agent_id": "stock-1", "what": "result"}}} {
		code, other := r.submit(agentKey(auth.SetupAgentID, ""), handing(to...))
		if code != http.StatusCreated || slices.Contains(versions, other["version"]) {
			t.Errorf("%v: %d, the version of another hand-off", to, code)
		}
		versions = append(versions, other["version"])
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": versions[1]}); rr.Code != http.StatusConflict {
		t.Errorf("confirmed at the version without it: %d %s", rr.Code, rr.Body)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK && rr.Code != http.StatusCreated {
		t.Errorf("not confirmed as read: %d %s", rr.Code, rr.Body)
	}
	// Whoever runs the two reads it from the draft that was signed.
	if kept, err := r.drafts.Get(t.Context(), "t1", d["id"].(string)); err != nil || len(kept.HandsTo) != 1 || kept.HandsTo[0].AgentID != "billing-1" || kept.Status != agentdrafts.Confirmed {
		t.Errorf("kept as %+v, %v", kept.HandsTo, err)
	}
}

// Invariant: work goes only to an agent at work on the same account, each named once
// Category: authority
// Attack: another account's agent, one that ended under the same name, itself, or something else than the result
// Refused: nothing is drafted, on a submit or a preview, and the reason says which
func TestAHandOffIsToAnAgentAtWorkHere(t *testing.T) {
	r := newDraftRig(t, WithMandatesAgents(theAgents(t)))
	to := func(id string) map[string]any { return map[string]any{"agent_id": id, "what": "result"} }
	for name, c := range map[string]struct {
		to   []map[string]any
		says string
	}{
		"another account's":  {[]map[string]any{to("billing-2")}, "no agent at work"},
		"one that ended":     {[]map[string]any{to("old-1")}, "no agent at work"},
		"its name":           {[]map[string]any{to("Billing")}, "no agent at work"},
		"itself":             {[]map[string]any{to("rae")}, "agent"},
		"one with no name":   {[]map[string]any{to("plain-1")}, "no name"},
		"one named by marks": {[]map[string]any{to("marks-1")}, "nothing to read"},
		"one twice":          {[]map[string]any{to("billing-1"), to("billing-1")}, "twice"},
		"three":              {[]map[string]any{to("billing-1"), to("stock-1"), to("post-1")}, "at most 2"},
		"its mailbox":        {[]map[string]any{{"agent_id": "billing-1", "what": "mailbox"}}, "what is result"},
		"nothing said":       {[]map[string]any{{"agent_id": "billing-1"}}, "what is result"},
	} {
		if code, out := r.submit(agentKey(auth.SetupAgentID, ""), handing(c.to...)); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), c.says) {
			t.Errorf("%s: %d %v", name, code, out)
		}
		if rr := doApproved(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts/preview", handing(c.to...)); rr.Code != http.StatusBadRequest {
			t.Errorf("%s, previewed: %d", name, rr.Code)
		}
	}
	if code, _ := newDraftRig(t).submit(agentKey(auth.SetupAgentID, ""), handing(to("billing-1"))); code != http.StatusServiceUnavailable {
		t.Errorf("with the agents unread: %d", code)
	}
}

// Cards nobody can read whole take no hand-off, and a preview says so as the submit does: never the hand-off's line alone.
func TestAPreviewRefusesAHandOffAsTheSubmitDoes(t *testing.T) {
	r := newDraftRig(t, WithMandatesAgents(theAgents(t)), WithMandatesToolTitles(unreadableClasses{}))
	body := handing(map[string]any{"agent_id": "billing-1", "what": "result"})
	code, out := r.submit(agentKey(auth.SetupAgentID, ""), body)
	rr := doApproved(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts/preview", body)
	if code != http.StatusConflict || rr.Code != code || !strings.Contains(rr.Body.String(), "nobody could read what they'd approve") {
		t.Errorf("submitted %d %v, previewed %d %s", code, out, rr.Code, rr.Body)
	}
}

// An agent with no tools hands its work on too: its one line is that, and a preview reads as the draft will.
func TestAnAgentWithNoToolsHandsItsWorkOn(t *testing.T) {
	r := newDraftRig(t, WithMandatesAgents(theAgents(t)))
	body := map[string]any{"agent_id": "door", "label": "Door", "cards": []any{}, "no_tools": true, "hands_to": []map[string]any{{"agent_id": "billing-1", "what": "result"}}}
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), body)
	if l := lastLine(d); code != http.StatusCreated || l == nil || l["category"] != "hands_to" {
		t.Fatalf("%d %v", code, d)
	}
	rr := doApproved(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts/preview", body)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"hands_to"`) || !strings.Contains(rr.Body.String(), "hands its result to") {
		t.Errorf("previewed as %d %s", rr.Code, rr.Body)
	}
}

// Invariant: what's signed of a hand-off is still so at the yes
// Category: truth
// Attack: the agent that gets the work ends, or its record can't be read, between the draft and the yes
// Refused: the yes, at the very version read; one that has only another name now gets the work still
func TestAHandOffToAnAgentThatEndedIsntSigned(t *testing.T) {
	made := theAgents(t)
	r := newDraftRig(t, WithMandatesAgents(made))
	confirm := func(d map[string]any) int {
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}).Code
	}
	_, toStock := r.submit(agentKey(auth.SetupAgentID, ""), handing(map[string]any{"agent_id": "stock-1", "what": "result"}))
	if err := made.Archive(t.Context(), "t1", "stock-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code := confirm(toStock); code != http.StatusConflict {
		t.Errorf("signed for an agent that ended: %d", code)
	}
	_, toBilling := r.submit(agentKey(auth.SetupAgentID, ""), handing(map[string]any{"agent_id": "billing-1", "what": "result"}))
	if err := made.Ensure(t.Context(), agents.Agent{TenantID: "t1", ID: "billing-1", Name: "Invoices"}); err != nil {
		t.Fatal(err)
	}
	if code := confirm(toBilling); code != http.StatusOK {
		t.Errorf("one that was renamed: %d", code)
	}
}
