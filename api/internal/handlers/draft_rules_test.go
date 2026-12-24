package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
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
		body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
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
		upTo80  = `{"currency":"EUR","most":8000,"of":"sum(amount)","past":"asks","wait_seconds":86400,"window":"each"}`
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
	if plain := agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines, retired...); stored.Version != agentdrafts.VersionRuled(plain, digest, stored.RuleActions) {
		t.Error("the version signed doesn't name the rules")
	}
	path := "/v1/me/agent-drafts/" + stored.ID
	// Not before it's said what of them was the assistant's idea.
	if code, out := post(path+"/confirm", map[string]any{"version": stored.Version}); code != http.StatusConflict || mustJSON(t, waiting["missing"]) != `["suggested"]` {
		t.Errorf("confirmed with nobody saying whose idea it was: %d %v, missing %v", code, out, waiting["missing"])
	}
	code, waiting = post(path+"/complete", map[string]any{"version": stored.Version, "suggested": []any{}})
	if stored, err = r.drafts.Get(t.Context(), "t1", stored.ID); err != nil || code != http.StatusOK || waiting["missing"] != nil || waiting["version"] != stored.Version {
		t.Fatalf("completed: %d %v %v", code, err, waiting)
	}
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
	// Nor one that hasn't started: passed over, it would come into force beside them, named nowhere. One revoked since is gone.
	starts := ends
	starts.ID, starts.Subject, starts.ValidFrom, starts.ValidUntil = "starts", "noa", r.now.AddDate(0, 0, 2), time.Time{}
	if err := r.store.Issue(t.Context(), starts, "owner"); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "noa", "label": "Noa", "rules": all}); code != http.StatusConflict || out["error"] != "card_not_a_rule" {
		t.Errorf("rules beside a Card that starts later: %d %v", code, out)
	}
	if err := r.store.Revoke(t.Context(), "t1", "starts", r.now); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "noa", "label": "Noa", "rules": all}); code != http.StatusOK {
		t.Errorf("rules after that Card was revoked: %d %v", code, out)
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

// Invariant: what was the assistant's idea is said on its owner's session, on the lines they read and in the version they sign
// Category: truth, and the yes
// Attack: the assistant says that a figure was its owner's; a version read before the marks is confirmed; a mark is put on
// another figure, or a second answer takes the place of the first
// Refused: marks from an agent's key are dropped, and it can't complete a draft; the version read before is refused; each mark
// names a rule and a limit of it; they're said once
func TestWhoseIdeaARuleWasIsSaidBeforeItsSigned(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	coach := agentKey("setup-agent", "")
	send := func(id auth.Identity, method, path string, body any) (int, map[string]any) {
		rr := do(t, r.mux, id, method, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(`{"agent_id":"new","label":"New","suggested":[],
		"actions":[{"tool":"refund","action":"refund_charge"},{"tool":"post","action":"post_message"}],
		"rules":[{"tool":"refund","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},
			{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]},{"tool":"post","each_call":"runs"}]}`), &body)
	code, d := send(coach, http.MethodPost, "/v1/me/agent-drafts", body)
	if code != http.StatusCreated || mustJSON(t, d["missing"]) != `["suggested"]` || d["suggested"] != nil {
		t.Fatalf("the assistant's own word was taken: %d %v %v", code, d["missing"], d["suggested"])
	}
	path := "/v1/me/agent-drafts/" + fmtAny(d["id"])
	marks := []any{map[string]any{"tool": "refund", "limit": 1}, map[string]any{"tool": "post"}}
	if code, _ := send(coach, http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": marks}); code != http.StatusForbidden {
		t.Errorf("the assistant completes it: %d", code)
	}
	for name, bad := range map[string]any{
		"nothing said":           map[string]any{"version": d["version"]},
		"another tool":           map[string]any{"version": d["version"], "suggested": []any{map[string]any{"tool": "gone"}}},
		"a third limit":          map[string]any{"version": d["version"], "suggested": []any{map[string]any{"tool": "refund", "limit": 2}}},
		"the same twice":         map[string]any{"version": d["version"], "suggested": []any{marks[0], marks[0]}},
		"something besides them": map[string]any{"version": d["version"], "suggested": marks, "rules": []any{}},
	} {
		if code, _ := send(admin(), http.MethodPost, path+"/complete", bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, _ := send(admin(), http.MethodPost, path+"/complete", map[string]any{"version": "another", "suggested": marks}); code != http.StatusConflict {
		t.Errorf("another version: %d", code)
	}
	code, marked := send(admin(), http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": marks})
	if code != http.StatusOK || marked["version"] == d["version"] || marked["missing"] != nil {
		t.Fatalf("completed: %d %v", code, marked)
	}
	lines := []string{}
	for _, l := range jsonObjects(marked["category_lines"]) {
		if l["suggested"] == true {
			lines = append(lines, fmtAny(l["words"]))
		}
	}
	slices.Sort(lines)
	if want := []string{"Coach's suggestion: post message", "Coach's suggestion: €200 in total a day, then calls are refused"}; !slices.Equal(lines, want) {
		t.Errorf("the lines marked: %q, want %q", lines, want)
	}
	// Every term said by Card is among the lines drawn still, a marked one in its marked words.
	drawn := mustJSON(t, marked["category_lines"])
	for id, terms := range marked["terms"].(map[string]any) {
		for _, w := range terms.([]any) {
			if !strings.Contains(drawn, mustJSON(t, w)) {
				t.Errorf("Card %s: %q isn't drawn", id, w)
			}
		}
	}
	held := []string{}
	for _, h := range jsonObjects(marked["holds"]) {
		if h["suggested"] == true {
			held = append(held, fmtAny(h["action"]))
		}
		for _, l := range jsonObjects(h["limits"]) {
			if l["suggested"] == true {
				held = append(held, fmtAny(h["action"])+" "+fmtAny(l["window"]))
			}
		}
	}
	if !slices.Equal(held, []string{"post_message", "refund_charge calendar_day"}) {
		t.Errorf("marked in what the Cards hold: %q", held)
	}
	if code, _ := send(admin(), http.MethodPost, path+"/complete", map[string]any{"version": marked["version"], "suggested": []any{}}); code != http.StatusConflict {
		t.Errorf("said a second time: %d", code)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusConflict {
		t.Errorf("the version read before the marks: %d", rr.Code)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": marked["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("confirmed as marked: %d %s", rr.Code, rr.Body.String())
	}
	// Confirmed, it says so to a mark, and never that KIFF couldn't read it.
	if code, out := send(admin(), http.MethodPost, path+"/complete", map[string]any{"version": marked["version"], "suggested": marks}); code != http.StatusConflict {
		t.Errorf("marked once it's confirmed: %d %v", code, out)
	}
}

// Invariant: a mark is shown, or refused by name
// Category: truth, and the yes
// Attack: a figure spelled with a space is marked, its Card spells it without, and the line reads as its owner's own
// Refused: one spelling, the Card's; a mark no Card holds is named, and the draft stays unsaid
func TestAMarkIsNeverTakenAndShownNowhere(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	send := func(id auth.Identity, path, raw string) (int, map[string]any) {
		var body, out map[string]any
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		rr := do(t, r.mux, id, http.MethodPost, path, body)
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	draft := func(tool, action, each, limits, more string) string {
		return `{"agent_id":"new","label":"New","actions":[{"tool":"` + tool + `","action":"` + action + `"}],"rules":[{"tool":"` + tool + `","each_call":"` + each + `","limits":[` + limits + `]}]` + more + `}`
	}
	const drafts = "/v1/me/agent-drafts"
	for of, right := range map[string]string{"sum( quantity )": "sum(quantity)", " count": "count", "sum(quantity) ": "sum(quantity)"} {
		code, out := send(agentKey("setup-agent", ""), drafts, draft("post", "post_message", "runs", `{"of":"`+of+`","most":5,"window":"calendar_day","past":"asks"}`, ""))
		if problems := jsonObjects(out["problems"]); code != http.StatusUnprocessableEntity || len(problems) != 1 || mustJSON(t, problems[0]["can"]) != `["`+right+`"]` {
			t.Errorf("a limit of %q: %d %v", of, code, out)
		}
	}
	// Every refund asks, so a figure past which one asks is on no Card: the mark on it is refused, by name.
	limits := `{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}`
	code, d := send(agentKey("setup-agent", ""), drafts, draft("refund", "refund_charge", "asks", limits, ""))
	if code != http.StatusCreated {
		t.Fatalf("drafted: %d %v", code, d)
	}
	path, version := drafts+"/"+fmtAny(d["id"])+"/complete", mustJSON(t, d["version"])
	code, out := send(admin(), path, `{"version":`+version+`,"suggested":[{"tool":"refund","limit":0},{"tool":"refund","limit":1}]}`)
	if code != http.StatusUnprocessableEntity || out["error"] != "suggested_not_held" || mustJSON(t, out["unheld"]) != `[{"limit":0,"tool":"refund"}]` {
		t.Errorf("a mark on a limit no Card holds: %d %v", code, out)
	}
	if code, out = send(admin(), path, `{"version":`+version+`,"suggested":[{"tool":"refund","limit":1}]}`); code != http.StatusOK || !strings.Contains(mustJSON(t, out["category_lines"]), "Coach's suggestion: €200") {
		t.Errorf("the other, said again without it: %d %v", code, out["category_lines"])
	}
	// The same where someone who may confirm sends them with the draft, and nothing is stored.
	preview := draft("refund", "refund_charge", "asks", limits, "")
	_, shown := send(admin(), drafts+"/preview", preview)
	waiting, _ := r.drafts.Waiting(t.Context(), "t1", r.now)
	rr := doApproved(t, r.mux, admin(), http.MethodPost, drafts, json.RawMessage(draft("refund", "refund_charge", "asks", limits, `,"openings_digest":`+mustJSON(t, shown["openings_digest"])+`,"suggested":[{"tool":"refund","limit":0}]`)))
	if after, _ := r.drafts.Waiting(t.Context(), "t1", r.now); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "holds refund's limit 0,") || len(after) != len(waiting) {
		t.Errorf("sent with the draft: %d %s, %d waiting and %d before", rr.Code, rr.Body.String(), len(after), len(waiting))
	}
}

// A refusal says why, whichever way it's answered.
func TestARefusalOfRulesSaysWhy(t *testing.T) {
	if got := refuseRules(http.StatusServiceUnavailable, "holds_unread", "try again").message(); got != "try again" {
		t.Errorf("in words: %q", got)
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
		"three posts a day, then ask":     {`{"tool":"post_message","each_call":"runs","limits":[{"of":"count","most":3,"window":"calendar_day","past":"asks"}]}`, `runs [{"most":3,"of":"count","past":"asks","wait_seconds":86400,"window":"calendar_day"}]`},
		"up to 50 alone, 200 a day, one a week for each": {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},{"of":"count","most":1,"window":"rolling_7d","past":"refused","per":"customer"},{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]}`,
			`runs [{"most":1,"of":"count","past":"refused","per":"customer","window":"rolling_7d"},{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"calendar_day"},{"currency":"EUR","most":5000,"of":"sum(amount)","past":"asks","wait_seconds":86400,"window":"each"}]`},
		"one a week for each customer":         {`{"tool":"refund_charge","each_call":"asks","limits":[{"of":"count","most":1,"window":"rolling_7d","past":"refused","per":"customer"}]}`, `asks [{"most":1,"of":"count","past":"refused","per":"customer","window":"rolling_7d"}]`},
		"three a day, and two hours to answer": {`{"tool":"post_message","each_call":"runs","wait":"2h","limits":[{"of":"count","most":3,"window":"calendar_day","past":"asks"}]}`, `runs [{"most":3,"of":"count","past":"asks","wait_seconds":7200,"window":"calendar_day"}]`},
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
