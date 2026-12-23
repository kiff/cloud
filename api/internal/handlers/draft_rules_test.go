package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

const rulesYAML = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: refund_charge
    allowed_states: [requested]
    required_parameters: [amount]
    parameters:
      - {name: amount, type: int, min: 1, unit: EUR, scale: 2}
      - {name: customer, type: string}
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: move_stock
    allowed_states: [requested]
    parameters:
      - {name: quantity, type: int, min: 1}
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: read_charge
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: post_message
    allowed_states: [requested]
    required_permissions: [tools.call]
    risk: low
    approval: never
    executor: cloud.proxy
`

// Invariant: a draft made from the rules a person agreed stores and issues the Cards KIFF writes from them, and a change signs
// only the Card it changes
// Category: authority
// Attack: a caller sends its own Cards beside the rules; a preview shows other Cards than the submit stores; changing one figure
// signs every Card again, or forgets the day's spending; rules written over a Card that says more than a rule does
// Refused: rules with Cards, 400; a rule KIFF can't hold, 422 with each one named; a Card no rule makes stays as it is, 409; the
// Cards that stand keep their revision
func TestADraftIsMadeFromTheRulesAgreed(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	limit := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": window, "past": past}
	}
	rules := func(each int) []any {
		return []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(each, "each", "asks"), limit(20000, "calendar_day", "refused")}},
			map[string]any{"tool": "read_charge", "each_call": "runs"}}
	}
	post := func(path string, body map[string]any) (int, map[string]any) {
		if rules, ok := body["rules"].([]any); ok {
			// Each rule is for the account's tool of its own name.
			actions := []any{}
			for _, x := range rules {
				actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
			}
			body["actions"] = actions
		}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	sign := func(rules []any) (int, map[string]any) {
		t.Helper()
		body := map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules}
		code, shown := post("/v1/me/agent-drafts/preview", body)
		if code != http.StatusOK {
			t.Fatalf("preview: %d %v", code, shown)
		}
		body["openings_digest"] = shown["openings_digest"]
		code, out := post("/v1/me/agent-drafts", body)
		if code == http.StatusCreated && count(shown["cards"]) != count(out["cards"]) {
			t.Fatalf("shown %v, stored %v", shown["cards"], out["cards"])
		}
		return code, out
	}
	inForce := func() map[string]int64 {
		out := map[string]int64{}
		ms, _ := r.store.List(context.Background(), "t1")
		for _, m := range ms {
			if m.Active(r.now) {
				revs, _ := r.store.Revisions(context.Background(), "t1", m.ID)
				out[m.ID] = int64(len(revs))
			}
		}
		return out
	}

	code, out := sign(rules(5000))
	if code != http.StatusCreated || out["status"] != "confirmed" || len(inForce()) != 3 {
		t.Fatalf("the first draft: %d %v, in force %v", code, out, inForce())
	}
	before := inForce()
	holds := func(out map[string]any, want string) {
		t.Helper()
		if got := mustJSON(t, out["holds"]); got != want {
			t.Errorf("what the Cards hold:\n%s\nwant\n%s", got, want)
		}
	}
	const (
		read    = `{"action":"read_charge","ceiling":true,"each_call":"runs","limits":[],"opens":[],"wait_seconds":86400}`
		money   = `"opens":[{"class":"money","within":true}]`
		inADay  = `{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"calendar_day"}`
		upTo80  = `{"currency":"EUR","most":8000,"of":"sum(amount)","past":"asks","window":"each"}`
		refunds = `{"action":"refund_charge","ceiling":true,"each_call":"runs","limits":[`
	)

	// "Make it 80": one Card is signed, under its own id; the others stand.
	code, out = sign(rules(8000))
	if code != http.StatusCreated || len(out["cards"].([]any)) != 1 {
		t.Fatalf("one figure changed: %d, %d Cards", code, len(out["cards"].([]any)))
	}
	if _, shown := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules(9000)}); shown["rules_digest"] == nil || count(shown["cards"]) != 1 {
		t.Errorf("a preview without its rules' digest: %v", shown["rules_digest"])
	}
	holds(preview(t, post, rules(8000), []any{map[string]any{"tool": "post_message", "each_call": "runs"}}),
		"["+`{"action":"post_message","ceiling":true,"each_call":"runs","limits":[],"opens":[],"wait_seconds":86400},`+read+","+refunds+inADay+","+upTo80+"],"+money+`,"wait_seconds":86400}]`)
	changed := 0
	for id, n := range inForce() {
		if before[id] == 0 || n < before[id] || n > before[id]+1 {
			t.Errorf("Card %s: revision %d, was %d", id, n, before[id])
		}
		if n != before[id] {
			changed++
		}
	}
	if changed != 1 || len(inForce()) != 3 {
		t.Fatalf("one figure changed %d Cards: %v, were %v", changed, inForce(), before)
	}

	// The figure for each goes: the lines and the data are read with its Card gone, never beside it.
	fewer := []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(20000, "calendar_day", "refused")}}, map[string]any{"tool": "read_charge", "each_call": "runs"}}
	holds(preview(t, post, fewer, nil), "["+read+","+strings.Replace(refunds, `"ceiling":true`, `"ceiling":false`, 1)+inADay+"],"+money+"}]")

	// The figure for each goes, and posting comes: one Card ends as the other starts, on one yes.
	stands := inForce()
	code, out = sign([]any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(20000, "calendar_day", "refused")}},
		map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "runs"}})
	if code != http.StatusCreated || len(out["retires"].([]any)) != 1 || len(inForce()) != 2 {
		t.Fatalf("a figure taken away: %d, ends %v, in force %v", code, out["retires"], inForce())
	}
	for id := range inForce() {
		if stands[id] == 0 {
			t.Errorf("a Card that stands was written again as %s", id)
		}
	}

	// Only taken away: posting goes, nothing is written again, and the Card that held it ends on the yes.
	all := []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(20000, "calendar_day", "refused")}},
		map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "runs"}}
	stands = inForce()
	code, out = sign(all[:1])
	if code != http.StatusCreated || out["status"] != "confirmed" || out["cards"] != nil && len(out["cards"].([]any)) != 0 || len(out["retires"].([]any)) != 1 || out["no_tools"] == true {
		t.Fatalf("only taken away: %d %v", code, out)
	}
	left := inForce()
	if len(left) != len(stands)-1 {
		t.Fatalf("taken away: in force %v, were %v", left, stands)
	}
	for id, n := range left {
		if stands[id] != n {
			t.Errorf("Card %s was written again: revision %d, was %d", id, n, stands[id])
		}
	}
	// Everything taken away: nothing is left in force.
	if code, out = sign([]any{}); code != http.StatusCreated || len(inForce()) != 0 {
		t.Fatalf("all of it taken away: %d %v, in force %v", code, out, inForce())
	}
	if code, out = sign(all); code != http.StatusCreated {
		t.Fatalf("agreed again: %d %v", code, out)
	}

	for name, c := range map[string]struct {
		body map[string]any
		code int
		says string
	}{
		"Cards beside the rules": {map[string]any{"rules": rules(5000), "cards": []any{card("mine", "rae")}}, http.StatusBadRequest, "rules_alone"},
		"the rules in force": {map[string]any{"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(20000, "calendar_day", "refused")}},
			map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "runs"}}}, http.StatusConflict, "nothing_to_sign"},
		"two KIFF can't hold": {map[string]any{"rules": []any{map[string]any{"tool": "gone", "each_call": "runs"},
			map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(100, "month", "asks")}}}}, http.StatusUnprocessableEntity, "limits[0].window"},
	} {
		c.body["agent_id"], c.body["label"] = "rae", "Rae"
		for _, path := range []string{"/v1/me/agent-drafts/preview", "/v1/me/agent-drafts"} {
			if code, out := post(path, c.body); code != c.code || !strings.Contains(mustJSON(t, out), c.says) {
				t.Errorf("%s, %s: %d %v; want %d and %s", name, path, code, out, c.code, c.says)
			}
		}
	}

	// Drafted by the agent, it waits: the rules are kept as agreed, their digest is in the version signed, and drafted again it's
	// the same draft. Taking a limit away takes the fingerprint, though nothing new is written.
	looser := []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(20000, "calendar_day", "refused"), limit(90000, "rolling_7d", "refused")}},
		map[string]any{"tool": "read_charge", "each_call": "runs"}, map[string]any{"tool": "post_message", "each_call": "runs"}}
	if code, out := sign(looser); code != http.StatusCreated {
		t.Fatalf("a week's figure beside the day's: %d %v", code, out)
	}
	asked := map[string]any{"agent_id": "rae", "label": "Rae", "rules": all, "actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"},
		map[string]any{"tool": "read_charge", "action": "read_charge"}, map[string]any{"tool": "post_message", "action": "post_message"}}}
	rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", asked)
	var waiting map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &waiting)
	var agreed []cardrules.Rule
	_ = json.Unmarshal([]byte(mustJSON(t, all)), &agreed)
	digest, _ := cardrules.Digest(agreed)
	stored, err := r.drafts.Get(t.Context(), "t1", fmtAny(waiting["id"]))
	if err != nil || waiting["status"] != "draft" || waiting["rules_digest"] != digest || count(waiting["rules"]) != 3 || waiting["confirm_key"] != "critical" ||
		!strings.Contains(mustJSON(t, waiting["widens"]), "€900") {
		t.Fatalf("waiting: %d %v %v", rr.Code, err, waiting)
	}
	retired := []string{}
	for _, x := range stored.Retires {
		retired = append(retired, x.ID)
	}
	if plain := agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines, retired...); stored.Version != agentdrafts.VersionRuled(plain, digest) {
		t.Error("the version signed doesn't name the rules")
	}
	path := "/v1/me/agent-drafts/" + stored.ID
	if rr := do(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": stored.Version}); rr.Code != http.StatusForbidden {
		t.Errorf("a limit taken away with no fingerprint: %d %s", rr.Code, rr.Body.String())
	}
	if code, again := post(path+"/redraft", map[string]any{}); code != http.StatusCreated || again["rules_digest"] != digest || again["version"] != stored.Version {
		t.Errorf("drafted again: %d %v", code, again)
	}
	if code, out := post(path+"/confirm", map[string]any{"version": stored.Version}); code != http.StatusOK || out["holds"] != nil {
		t.Errorf("confirmed: %d %v", code, out)
	}

	// Nor one with an end date: written again beside another tool, it would never end.
	ends := mandate.Mandate{ID: "ends", TenantID: "t1", Subject: "kim", Domain: gatewayDomain, OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "refund_charge"}}, ValidUntil: r.now.AddDate(0, 0, 20),
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Limit: 20000, Window: mandate.WindowCalendarDay}}}
	if err := r.store.Issue(t.Context(), ends, "owner"); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "kim", "label": "Kim", "rules": all}); code != http.StatusConflict || out["error"] != "card_not_a_rule" {
		t.Errorf("rules over a Card with an end date: %d %v", code, out)
	}

	// A Card that says more than a rule does is never written over.
	m := mandate.Mandate{ID: "coachs", TenantID: "t1", Subject: "sam", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, Grants: []mandate.Grant{{Action: "refund_charge"}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowCalendarDay},
			{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 9, Window: mandate.WindowRollingWeek}}}
	if err := r.store.Issue(context.Background(), m, "owner"); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/me/agent-drafts", map[string]any{"agent_id": "sam", "label": "Sam", "rules": rules(5000)}); code != http.StatusConflict || out["error"] != "card_not_a_rule" {
		t.Errorf("rules over a Card of two limits: %d %v", code, out)
	}
	if !slices.Contains(mapKeys(inForce()), "coachs") {
		t.Error("the Card is gone")
	}
}

// Invariant: what a draft from rules says its Cards hold is what they do, read from the Cards
// Category: truth
// Attack: money with no total is said to run as the rule asked, while each payment asks; a Card's figure, or what happens past
// it, is left out, or said as the rule had it and not as the Card has it
// Refused: each call and each figure is said as KIFF decides it, so one that differs from the rule shows
func TestWhatTheCardsHoldIsSaidAsKIFFDecides(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"move_stock":    tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	// A tool that moves an amount no Card of the agent limits is refused still, though its calls are counted.
	for _, limits := range []string{`[]`, `[{"of":"count","most":3,"window":"calendar_day","past":"refused"}]`} {
		var body map[string]any
		_ = json.Unmarshal([]byte(`{"agent_id":"new","label":"New","actions":[{"tool":"move_stock","action":"move_stock"}],"rules":[{"tool":"move_stock","each_call":"runs","limits":`+limits+`}]}`), &body)
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "limit the amount of move_stock(quantity)") {
			t.Errorf("an amount with no limit, %s: %d %s", limits, rr.Code, rr.Body.String())
		}
	}
	for name, c := range map[string]struct{ rule, want string }{
		"money, and no figure":            {`{"tool":"refund_charge","each_call":"runs"}`, `asks []`},
		"ask me before every payment":     {`{"tool":"refund_charge","each_call":"asks"}`, `asks []`},
		"up to 50 alone, and no total":    {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"}]}`, `asks []`},
		"200 a week, by yourself":         {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":20000,"currency":"EUR","window":"rolling_7d","past":"refused"}]}`, `runs [{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"rolling_7d"}]`},
		"each asks, never past 200 a day": {`{"tool":"refund_charge","each_call":"asks","limits":[{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]}`, `asks [{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"calendar_day"}]`},
		"three posts a day, then ask":     {`{"tool":"post_message","each_call":"runs","limits":[{"of":"count","most":3,"window":"calendar_day","past":"asks"}]}`, `runs [{"most":3,"of":"count","past":"asks","window":"calendar_day"}]`},
		"up to 50 alone, 200 a day, one a week for each": {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},{"of":"count","most":1,"window":"rolling_7d","past":"refused","per":"customer"},{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]}`,
			`runs [{"most":1,"of":"count","past":"refused","per":"customer","window":"rolling_7d"},{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"calendar_day"},{"currency":"EUR","most":5000,"of":"sum(amount)","past":"asks","window":"each"}]`},
		"one a week for each customer": {`{"tool":"refund_charge","each_call":"asks","limits":[{"of":"count","most":1,"window":"rolling_7d","past":"refused","per":"customer"}]}`, `asks [{"most":1,"of":"count","past":"refused","per":"customer","window":"rolling_7d"}]`},
	} {
		var rule map[string]any
		_ = json.Unmarshal([]byte(c.rule), &rule)
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "new", "label": "New", "rules": []any{rule},
			"actions": []any{map[string]any{"tool": rule["tool"], "action": rule["tool"]}}})
		var out struct {
			Holds []struct {
				EachCall string `json:"each_call"`
				Limits   []any  `json:"limits"`
			} `json:"holds"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		if rr.Code != http.StatusOK || len(out.Holds) != 1 {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body.String())
			continue
		}
		if got := out.Holds[0].EachCall + " " + mustJSON(t, out.Holds[0].Limits); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// preview is what KIFF answers to a preview of rules and more.
func preview(t *testing.T, post func(string, map[string]any) (int, map[string]any), rules, more []any) map[string]any {
	t.Helper()
	code, out := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "rules": append(slices.Clone(rules), more...)})
	if code != http.StatusOK {
		t.Fatalf("preview: %d %v", code, out)
	}
	return out
}

// count is how many a list read from JSON holds, none for null.
func count(v any) int {
	l, _ := v.([]any)
	return len(l)
}

func mapKeys(m map[string]int64) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
