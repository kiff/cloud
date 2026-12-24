package handlers

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: one yes for a whole job: the rules its person agreed, the sign-ins they need, and who gets the result, each read
// and in the one version that's signed, as it's told whose idea each rule was
// Category: authority
// Attack: a connection gives a tool no rule is for; saying whose idea a rule was drops the connections or the hand-off; the
// version read before is signed; planque is told of another version than the one signed
// Refused: the draft; and at the end planque rebuilds the signed version from what it's given, and the Cards are the rules'
func TestOneYesIsOverRulesConnectionsAndAHandOff(t *testing.T) {
	r := newConnectRigOn(t, newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesAgents(theAgents(t)), WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	})))
	apps := func(tools ...string) []agentdrafts.Connect {
		return []agentdrafts.Connect{{Grant: "grt_shop", Digest: strings.Repeat("a", 64), App: "Shop", Account: "ana@example.com", Tools: tools},
			{Grant: "grt_chat", Digest: strings.Repeat("b", 64), App: "Chat", Account: "", Tools: []string{"post_message"}}}
	}
	job := func(cs []agentdrafts.Connect) map[string]any {
		var body map[string]any
		_ = json.Unmarshal([]byte(`{"agent_id":"new","label":"New","hands_to":[{"agent_id":"billing-1","what":"result"}],
			"actions":[{"tool":"refund","action":"refund_charge"},{"tool":"read","action":"read_charge"},{"tool":"post","action":"post_message"}],
			"rules":[{"tool":"refund","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},
				{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]},{"tool":"read","each_call":"runs"},{"tool":"post","each_call":"runs"}]}`), &body)
		body["connections"] = cs
		return body
	}
	submit := func(body map[string]any) (int, map[string]any) { // as the assistant does: by its key, nothing signed
		rr := do(t, r.mux, agentKey(auth.SetupAgentID, ""), http.MethodPost, "/v1/me/agent-drafts", body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	if code, out := submit(job(apps("refund_charge", "move_stock"))); code != http.StatusBadRequest {
		t.Errorf("a connection gives a tool no rule is for: %d %v", code, out)
	}
	code, d := submit(job(apps("refund_charge", "read_charge")))
	if code != http.StatusCreated || d["rules_digest"] == nil || d["missing"] == nil {
		t.Fatalf("%d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	read := d["version"].(string)
	code, d = r.call(r.phone, http.MethodPost, path+"/complete", `{"version":"`+read+`","suggested":[{"tool":"post"}]}`, r.signed(r.deviceKey, path+"/complete", `{"version":"`+read+`","suggested":[{"tool":"post"}]}`, ""))
	if code != http.StatusOK || d["version"] == read {
		t.Fatalf("completed: %d %v", code, d)
	}
	kinds := map[any]int{}
	for _, l := range jsonObjects(d["category_lines"]) {
		kinds[l["category"]]++
	}
	if kinds["connection"] != 2 || kinds["hands_to"] != 1 || kinds["limit"] == 0 || mustJSON(t, d["hands_to"]) == "null" {
		t.Errorf("read above the yes: %v", kinds)
	}
	confirm := func(version string) (int, map[string]any) {
		body := `{"version":"` + version + `"}`
		return r.call(r.phone, http.MethodPost, path+"/confirm", body, r.signed(r.approvalKey, path+"/confirm", body, ""))
	}
	if code, _ := confirm(read); code != http.StatusConflict {
		t.Errorf("signed at the version read before: %d", code)
	}
	version := d["version"].(string)
	if code, out := confirm(version); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	_, got := r.call(r.planque, http.MethodGet, path+"/approval", "", "")
	var named []agentdrafts.Connect
	if json.Unmarshal([]byte(mustJSON(t, got["connections"])), &named) != nil || got["version"] != version || agentdrafts.VersionConnecting(got["inner_version"].(string), named) != version ||
		!reflect.DeepEqual(named, apps("refund_charge", "read_charge")) {
		t.Errorf("planque reads %v", got)
	}
	kept, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
	if err != nil || len(kept.HandsTo) != 1 || kept.HandsTo[0].AgentID != "billing-1" || len(kept.CardIDs) == 0 {
		t.Fatalf("kept %+v, %v", kept, err)
	}
	for _, id := range kept.CardIDs {
		if !r.cardActive(id) {
			t.Errorf("the Card %s isn't in force", id)
		}
	}
}
