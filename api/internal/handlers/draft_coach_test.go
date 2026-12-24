package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/contract"
)

// Invariant: a job's yes gives Coach the tools its person was shown, and only by a digest inside the body their key signed
// Category: authority
// Attack: a confirm says nothing of Coach, or names another list, or is signed by no approval key, or is a trial's; an agent's
// key or an app that never asked is offered the line; an account that has one of the tools is offered them again
// Refused: with no digest nothing is given; each of the others is refused whole, and the job stays unconfirmed
func TestAJobsYesGivesCoachItsTools(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: refundCentsYAML}, WithMandatesCoachTools(true))
	path := "/v1/me/agent-drafts/"
	draft := func(agent string) (string, string) {
		t.Helper()
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{card(agent+"-refund", agent)}})
		if code != http.StatusCreated {
			t.Fatalf("submit: %d %v", code, d)
		}
		return d["id"].(string), d["version"].(string)
	}
	type offer struct {
		Digest string           `json:"digest"`
		Line   string           `json:"line"`
		Ahead  []map[string]any `json:"goes_ahead"`
		Asks   []map[string]any `json:"asks_first"`
	}
	offered := func(id auth.Identity, draft, query string) *offer {
		t.Helper()
		var v struct {
			Coach *offer `json:"coach"`
		}
		rr := do(t, r.mux, id, http.MethodGet, path+draft+query, nil)
		if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		return v.Coach
	}
	id, version := draft("rae")
	c := offered(admin(), id, "?coach=1")
	if c == nil || c.Digest != contract.CoachDigest(contract.CoachWithJob()) || !strings.HasPrefix(c.Line, "Coach can see your tafs") || len(c.Ahead) != 7 || len(c.Asks) != 6 {
		t.Fatalf("offered %+v", c)
	}
	if c.Ahead[0]["name"] != "See your tafs" || c.Ahead[0]["a_day"] != 500.0 || c.Asks[0]["a_day"] != nil {
		t.Errorf("drawn as %v and %v", c.Ahead[0], c.Asks[0])
	}
	if offered(admin(), id, "") != nil {
		t.Error("offered to an app that didn't ask")
	}
	confirm := func(draft string, body map[string]any, signed bool) (int, string) {
		t.Helper()
		send := do
		if signed {
			send = doApproved
		}
		rr := send(t, r.mux, admin(), http.MethodPost, path+draft+"/confirm", body)
		return rr.Code, rr.Body.String()
	}
	for name, x := range map[string]struct {
		body   map[string]any
		signed bool
		code   int
		says   string
	}{
		"another list":         {map[string]any{"version": version, "coach": strings.Repeat("a", 64)}, true, http.StatusConflict, "coach_changed"},
		"with no approval key": {map[string]any{"version": version, "coach": c.Digest}, false, http.StatusForbidden, "critical_key_required"},
		"in a trial":           {map[string]any{"version": version, "coach": c.Digest, "as": "trial"}, true, http.StatusBadRequest, "trial"},
		"over another version": {map[string]any{"version": strings.Repeat("b", 64), "coach": c.Digest}, true, http.StatusConflict, ""},
	} {
		if code, body := confirm(id, x.body, x.signed); code != x.code || !strings.Contains(body, x.says) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if d, err := r.drafts.Get(t.Context(), "t1", id); err != nil || d.Status != "draft" || d.CoachGiven != nil {
		t.Fatalf("after the refusals: %s %s %v", d.Status, d.CoachGiven, err)
	}
	if code, body := confirm(id, map[string]any{"version": version, "coach": c.Digest}, true); code != http.StatusOK {
		t.Fatalf("the yes: %d %s", code, body)
	}
	var kept []contract.CoachGiven
	if d, err := r.drafts.Get(t.Context(), "t1", id); err != nil || json.Unmarshal(d.CoachGiven, &kept) != nil || contract.CoachDigest(kept) != c.Digest {
		t.Errorf("kept %s, %v", d.CoachGiven, err)
	}
	// A yes to the job alone gives Coach nothing.
	other, version := draft("sam")
	if code, body := confirm(other, map[string]any{"version": version}, true); code != http.StatusOK {
		t.Fatalf("the job alone: %d %s", code, body)
	}
	if d, _ := r.drafts.Get(t.Context(), "t1", other); d.CoachGiven != nil {
		t.Errorf("the job alone gave %s", d.CoachGiven)
	}
}

// Only a new job on an account that has none of the tools is offered them, by a person who may give them, where KIFF knows
// where they are.
func TestCoachsToolsAreOfferedOnlyWhereTheyCanBeGiven(t *testing.T) {
	has := strings.Replace(refundCentsYAML, "actions:\n", "actions:\n  - name: taf_run\n    allowed_states: [requested]\n    executor: cloud.proxy\n    risk: low\n", 1)
	if has == refundCentsYAML {
		t.Fatal("the fixture has no actions")
	}
	for name, c := range map[string]struct {
		yaml string
		on   bool
		id   auth.Identity
		want bool
	}{
		"a new account":         {refundCentsYAML, true, admin(), true},
		"KIFF knows no address": {refundCentsYAML, false, admin(), false},
		"it has one of them":    {has, true, admin(), false},
		"an account's key":      {refundCentsYAML, true, func() auth.Identity { i := admin(); i.APIKey = true; return i }(), false},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: c.yaml}, WithMandatesCoachTools(c.on))
		code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
		if code != http.StatusCreated {
			t.Fatalf("%s: submit: %d %v", name, code, d)
		}
		rr := do(t, r.mux, c.id, http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string)+"?coach=1", nil)
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"coach":{`) != c.want {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}
}
