package handlers

import (
	"context"
	"encoding/json"
	"maps"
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
    parameters:
      - {name: channel, type: string}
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
	left := func(out map[string]any, want string) {
		t.Helper()
		if got := mustJSON(t, out["left_out"]); got != want {
			t.Errorf("what the rules leave out: %s, want %s", got, want)
		}
	}
	const gone80 = `{"action":"refund_charge","limit":{"currency":"EUR","most":8000,"of":"sum(amount)","past":"asks","window":"each"}}`
	left(preview(t, post, fewer, nil), "["+gone80+"]")
	left(preview(t, post, fewer[:1], nil), "["+gone80+`,{"action":"read_charge"}]`)
	left(preview(t, post, rules(9000), nil), "null")
	// "Ask me past 80" written as "ask me each time": both figures are there, and that it went ahead by itself isn't.
	each := rules(8000)
	each[0].(map[string]any)["each_call"] = "asks"
	left(preview(t, post, each, nil), `[{"action":"refund_charge","each_call":"runs"}]`)
	// Whoever drafts them hears it in the answer, before anybody is asked for a yes.
	var hears map[string]any
	coach := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "rules": fewer,
		"actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}, map[string]any{"tool": "read_charge", "action": "read_charge"}}})
	if _ = json.Unmarshal(coach.Body.Bytes(), &hears); coach.Code != http.StatusCreated {
		t.Fatalf("drafted by the assistant: %d %s", coach.Code, coach.Body)
	}
	left(hears, "["+gone80+"]")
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
	remain := inForce()
	if len(remain) != len(stands)-1 {
		t.Fatalf("taken away: in force %v, were %v", remain, stands)
	}
	for id, n := range remain {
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

	// How long a question of the Card that refuses would wait was kept on it from before, and rules that refuse say nothing of it: it's
	// still what's in force, and nothing to sign.
	kept := 0
	for id := range inForce() {
		if m, ok := cardIn(t, r, id); ok && m.OnExceed == mandate.OnExceedRefuse {
			m.HoldExpiry = 2 * time.Hour
			if err := r.store.Issue(t.Context(), m, "owner"); err != nil {
				t.Fatal(err)
			}
			kept++
		}
	}
	if code, out := post("/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "rules": all}); kept == 0 || code != http.StatusConflict || !strings.Contains(mustJSON(t, out), "nothing_to_sign") {
		t.Errorf("the rules in force, with a wait kept on %d Cards: %d %v", kept, code, out)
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
	if plain := agentdrafts.VersionNaming(agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines, retired...), stored.ToolNames); stored.Version != agentdrafts.VersionRuled(plain, digest, stored.RuleActions) {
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
	m := mandate.Mandate{ID: "coachs", TenantID: "t1", Subject: "sam", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner,
		Grants:     []mandate.Grant{{Action: "post_message", EntityStates: []string{"requested"}}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowCalendarDay}}}
	if err := r.store.Issue(context.Background(), m, "owner"); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/me/agent-drafts", map[string]any{"agent_id": "sam", "label": "Sam", "rules": rules(5000)}); code != http.StatusConflict || out["error"] != "card_not_a_rule" {
		t.Errorf("rules over a Card that says more than a rule: %d %v", code, out)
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
	if want := []string{"Coach's suggestion: post message", "Coach's suggestion: refund charge: €200 in total a day, UTC, then calls are refused"}; !slices.Equal(lines, want) {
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

// Invariant: a figure said in words stands beside those words on the line its owner signs, and only as that
// Category: truth, and the yes
// Attack: the assistant's figure is said to be its owner's with no words, with words for a tool, with too many, or with none to read
// Refused: each by name; two quotes on one line are the assistant's idea; and other words make another version
func TestAFigureSaidInWordsIsSignedBesideThem(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
	}))
	send := func(id auth.Identity, path string, body any) (int, map[string]any) {
		rr := do(t, r.mux, id, http.MethodPost, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	draft := func(agent string) map[string]any {
		var body map[string]any
		_ = json.Unmarshal([]byte(`{"agent_id":"`+agent+`","label":"New","actions":[{"tool":"refund","action":"refund_charge"}],
			"rules":[{"tool":"refund","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"},
				{"of":"sum(amount)","most":10000,"currency":"EUR","window":"each","past":"refused"},
				{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]}]}`), &body)
		code, d := send(agentKey("setup-agent", ""), "/v1/me/agent-drafts", body)
		if code != http.StatusCreated {
			t.Fatalf("drafted: %d %v", code, d)
		}
		return d
	}
	say := func(d map[string]any, marks ...any) (int, map[string]any) {
		return send(admin(), "/v1/me/agent-drafts/"+fmtAny(d["id"])+"/complete", map[string]any{"version": d["version"], "suggested": append([]any{}, marks...)})
	}
	words := func(limit int, said string) any {
		return map[string]any{"tool": "refund", "limit": limit, "words": said}
	}
	lines := func(d map[string]any) (out []string) {
		for _, l := range jsonObjects(d["category_lines"]) {
			if l["category"] == "limit" && l["suggested"] != true {
				out = append(out, fmtAny(l["words"]))
			}
		}
		return out
	}
	d := draft("new")
	for name, bad := range map[string]any{
		"for a tool":      map[string]any{"tool": "refund", "words": "two hundred a day"},
		"too many":        words(2, strings.Repeat("a", maxQuote+1)),
		"nothing to read": words(2, "…\n"),
	} {
		if code, out := say(d, bad); code != http.StatusBadRequest {
			t.Errorf("words %s: %d %v", name, code, out)
		}
	}
	code, said := say(d, words(2, "never over two hundred\na “day”"))
	if code != http.StatusOK {
		t.Fatalf("said: %d %v", code, said)
	}
	want := `Your words "never over two hundred a day": refund charge: €200 in total a day, UTC, then calls are refused`
	if got := lines(said); !slices.Contains(got, want) {
		t.Errorf("the lines: %q; want %q among them", got, want)
	}
	for _, h := range jsonObjects(said["holds"]) {
		for _, l := range jsonObjects(h["limits"]) {
			if l["suggested"] == true {
				t.Errorf("their own figure is held as the assistant's: %v", l)
			}
		}
	}
	other := draft("other")
	one, two := agentdrafts.VersionMarked("v", json.RawMessage(`[{"tool":"refund","limit":2,"words":"a"}]`)), agentdrafts.VersionMarked("v", json.RawMessage(`[{"tool":"refund","limit":2,"words":"b"}]`))
	if one == two {
		t.Error("other words, the same version")
	}
	// Each figure stands beside its own words, and beside no other's.
	code, both := say(other, words(0, "fifty by yourself"), words(1, "a hundred at most"))
	got := lines(both)
	for _, want := range []string{`Your words "fifty by yourself": refund charge: up to €50 each; more asks you first`,
		`Your words "a hundred at most": refund charge: up to €100 each; more is refused`, "refund charge: €200 in total a day, UTC, then calls are refused"} {
		if code != http.StatusOK || !slices.Contains(got, want) {
			t.Errorf("%d, the lines: %q; want %q among them", code, got, want)
		}
	}
	// A line of two figures has room for one quote.
	a, b, idea := figureMark{words: "fifty"}, figureMark{words: "a hundred"}, figureMark{suggested: true}
	for _, c := range [][3]figureMark{{a, {}, a}, {{}, a, a}, {a, a, a}, {a, b, idea}, {a, idea, idea}, {idea, a, idea}, {{}, {}, {}}} {
		if got := c[0].with(c[1]); got != c[2] {
			t.Errorf("%+v with %+v: %+v", c[0], c[1], got)
		}
	}
}

// Invariant: what's said of a figure is said of the tools it counts, and of no other limit with the same figure
// Category: truth, and the yes
// Attack: "never over fifty a day" is their word for refunds, and fifty a day over refunds and invoices together is the assistant's
// Refused: in either order the shared line is the assistant's idea, with no quote beside it, and theirs is theirs
func TestAQuoteStandsBesideItsOwnLimitAlone(t *testing.T) {
	pays := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"}
	yaml := strings.ReplaceAll(rulesYAML, "post_message", "send_invoice")
	money := strings.Index(yaml, "  - name: send_invoice")
	yaml = yaml[:money] + strings.Replace(yaml[money:], "    required_permissions", "    parameters:\n      - {name: amount, type: int, min: 1, unit: EUR, scale: 2}\n    required_permissions", 1)
	r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classedTools{"refund_charge": pays, "send_invoice": pays}))
	day := func(with ...any) map[string]any {
		l := map[string]any{"of": "sum(amount)", "most": 5000, "currency": "EUR", "window": "calendar_day", "past": "refused"}
		if len(with) > 0 {
			l["with"] = with
		}
		return l
	}
	own, shared := day(), day(map[string]any{"tool": "send_invoice"})
	for _, ownFirst := range []bool{true, false} {
		for _, quoteFirst := range []bool{true, false} {
			limits, at := []any{own, shared}, 0
			if !ownFirst {
				limits, at = []any{shared, own}, 1
			}
			marks := []any{map[string]any{"tool": "refund_charge", "limit": at, "words": "never over fifty a day"}, map[string]any{"tool": "refund_charge", "limit": 1 - at}}
			if !quoteFirst {
				slices.Reverse(marks)
			}
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "suggested": marks,
				"rules":   []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": limits}, map[string]any{"tool": "send_invoice", "each_call": "runs"}},
				"actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}, map[string]any{"tool": "send_invoice", "action": "send_invoice"}}})
			var out struct {
				Lines []map[string]any `json:"category_lines"`
				Holds []map[string]any `json:"holds"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
				t.Fatalf("own first %v, quote first %v: %d %s", ownFirst, quoteFirst, rr.Code, rr.Body)
			}
			var said []string
			for _, l := range out.Lines {
				if words := fmtAny(l["words"]); strings.Contains(words, "€50 in total") {
					said = append(said, words)
				}
			}
			slices.Sort(said)
			if want := []string{"Coach's suggestion: refund charge, send invoice: €50 in total a day, UTC, then calls are refused",
				`Your words "never over fifty a day": refund charge: €50 in total a day, UTC, then calls are refused`}; !slices.Equal(said, want) {
				t.Errorf("own first %v, quote first %v: %q", ownFirst, quoteFirst, said)
			}
			for _, h := range out.Holds {
				for _, l := range jsonObjects(h["limits"]) {
					if (l["with"] != nil) != (l["suggested"] == true) {
						t.Errorf("own first %v, quote first %v: %v holds %v", ownFirst, quoteFirst, h["action"], l)
					}
				}
			}
		}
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
	if code, out = send(admin(), path, `{"version":`+version+`,"suggested":[{"tool":"refund","limit":1}]}`); code != http.StatusOK || !strings.Contains(mustJSON(t, out["category_lines"]), "Coach's suggestion: refund charge: €200") {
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
		"money, and no figure":             {`{"tool":"refund_charge","each_call":"runs"}`, `asks []`},
		"ask me before every payment":      {`{"tool":"refund_charge","each_call":"asks"}`, `asks []`},
		"up to 50 alone, and no total":     {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":5000,"currency":"EUR","window":"each","past":"asks"}]}`, `asks []`},
		"200 a week, by yourself":          {`{"tool":"refund_charge","each_call":"runs","limits":[{"of":"sum(amount)","most":20000,"currency":"EUR","window":"rolling_7d","past":"refused"}]}`, `runs [{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"rolling_7d"}]`},
		"each asks, never past 200 a day":  {`{"tool":"refund_charge","each_call":"asks","limits":[{"of":"sum(amount)","most":20000,"currency":"EUR","window":"calendar_day","past":"refused"}]}`, `asks [{"currency":"EUR","most":20000,"of":"sum(amount)","past":"refused","window":"calendar_day"}]`},
		"three posts a day, UTC, then ask": {`{"tool":"post_message","each_call":"runs","limits":[{"of":"count","most":3,"window":"calendar_day","past":"asks"}]}`, `runs [{"most":3,"of":"count","past":"asks","wait_seconds":86400,"window":"calendar_day"}]`},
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

// Invariant: a Card that's no rule of its owner's stands when their rules change, and what they said themselves lasts
// Category: authority
// Attack: a change to a taf ends the Card it answers its mail by, in silence, or takes that Card's id for another tool; or it
// forgets what they said that a tool does, or the room they gave
// Refused: a Card of the platform's own tools is left as it is, whatever it looks like, and its tools aren't among what the
// rules hold; one of a server its owner marked the same way isn't; where KIFF can't say whose tools they are, nothing is written
func TestACardThatIsNoRulesStandsWhenTheRulesChange(t *testing.T) {
	yes, no := true, false
	classes := classedTools{
		"post_message":  {Class: mandate.ClassWrite, Known: true, HandsOutRead: true, Platform: &no},
		"read_charge":   {Class: mandate.ClassIrreversible, Unknown: true, Floor: mandate.ClassRead, HandsOutRead: true, Platform: &no},
		"refund_charge": {Class: mandate.ClassIrreversible, HandsOutRead: true, Platform: &yes},
	}
	calls := mandate.Quantity{Kind: mandate.KindCount}
	opens := []mandate.Opening{{Class: mandate.ClassIrreversible}}
	own := func(id string, change func(*mandate.Mandate)) mandate.Mandate {
		m := mandate.Mandate{ID: id, TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, HoldExpiry: time.Hour,
			Grants: []mandate.Grant{{Action: "refund_charge", Opens: opens}}, Aggregates: []mandate.Aggregate{{Quantity: calls, Window: mandate.WindowCalendarDay}}}
		change(&m)
		return m
	}
	rules := func(asks string) []any {
		return []any{map[string]any{"tool": "post_message", "each_call": asks}, map[string]any{"tool": "read_charge", "each_call": "runs"}}
	}
	body := func(rules []any) map[string]any {
		return map[string]any{"agent_id": "rae", "label": "Rae", "rules": rules,
			"actions": []any{map[string]any{"tool": "post_message", "action": "post_message"}, map[string]any{"tool": "read_charge", "action": "read_charge"}}}
	}
	for name, change := range map[string]func(*mandate.Mandate){
		"each send asked": func(*mandate.Mandate) {}, // just what a rule that asks makes
		"answers to some addresses": func(m *mandate.Mandate) {
			m.Grants[0].Resources, m.Aggregates[0].Limit = &mandate.ResourceScope{Parameter: "to", Values: []string{"ana@example.com"}}, 10
		},
		"one claim, to a date": func(m *mandate.Mandate) {
			m.ValidUntil, m.Aggregates[0] = time.Now().AddDate(1, 0, 0), mandate.Aggregate{Quantity: calls, Limit: 1, Window: mandate.WindowLifetime}
		},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classes))
		if err := r.store.Issue(t.Context(), own("the-platforms", change), "owner"); err != nil {
			t.Fatal(name, err)
		}
		for _, asks := range []string{"asks", "runs"} {
			b := body(rules(asks))
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
			var shown map[string]any
			_ = json.Unmarshal(rr.Body.Bytes(), &shown)
			if rr.Code != http.StatusOK || count(shown["holds"]) != 2 || strings.Contains(mustJSON(t, shown["holds"]), "refund_charge") ||
				!strings.Contains(mustJSON(t, shown["holds"]), `{"action":"read_charge","ceiling":false,"each_call":"asks"`) {
				t.Fatalf("%s, %s: %d %v", name, asks, rr.Code, shown)
			}
			b["openings_digest"], b["suggested"] = shown["openings_digest"], []any{}
			if rr = doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
				t.Fatalf("%s, %s: %d %s", name, asks, rr.Code, rr.Body)
			}
			m, ok := cardIn(t, r, "the-platforms")
			revs, _ := r.store.Revisions(t.Context(), "t1", "the-platforms")
			if !ok || !m.Active(r.now) || len(revs) != 1 || m.Grants[0].Action != "refund_charge" {
				t.Errorf("%s, %s: the platform's own Card is changed or gone: %+v, %d revisions", name, asks, m, len(revs))
			}
		}
	}

	// Not known whose, or a server its owner marked as the platform is marked: never passed over.
	for name, platform := range map[string]*bool{"not known": nil, "with no class for the moment": nil, "its owner's": &no} {
		cs := maps.Clone(classes)
		tc := cs["refund_charge"]
		tc.Platform = platform
		cs["refund_charge"] = tc
		if name == "with no class for the moment" {
			delete(cs, "refund_charge")
		}
		r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(unsaidTools{cs}))
		if err := r.store.Issue(t.Context(), own("theirs", func(*mandate.Mandate) {}), "owner"); err != nil {
			t.Fatal(err)
		}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body(rules("runs")))
		if platform == nil && rr.Code != http.StatusServiceUnavailable || platform != nil && (rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"id":"theirs"`)) {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body)
		}
	}

	// What they said that a tool does, and the room they gave, last as another rule changes.
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classes))
	m := own("reads", func(m *mandate.Mandate) {
		m.Grants, m.Aggregates = []mandate.Grant{{Action: "read_charge", Kind: mandate.ClassRead, KindFrom: "person"}}, nil
	})
	room := own("roomy", func(m *mandate.Mandate) {
		m.Grants = []mandate.Grant{{Action: "post_message"}}
		m.Aggregates[0] = mandate.Aggregate{Quantity: calls, Limit: 3, Window: mandate.WindowCalendarDay,
			ExtraRoom: []mandate.RoomGrant{{ID: "room-1", Amount: 2, Duration: mandate.RoomThisWindow, By: "owner", At: r.now, Window: mandate.WindowCalendarDay, Measure: mandate.MeasureAttempts, ExpiresAt: r.now.Add(time.Hour)}}}
	})
	for _, c := range []mandate.Mandate{m, room} {
		if err := r.store.Issue(t.Context(), c, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	b := body([]any{map[string]any{"tool": "post_message", "each_call": "runs", "limits": []any{map[string]any{"of": "count", "most": 5, "window": "calendar_day", "past": "asks"}}}, rules("runs")[1]})
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
	var shown map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &shown)
	b["openings_digest"], b["suggested"] = shown["openings_digest"], []any{}
	if rr = doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
		t.Fatalf("three turned into five: %d %s", rr.Code, rr.Body)
	}
	if m, _ := cardIn(t, r, "reads"); !m.Active(r.now) || m.Grants[0].Kind != mandate.ClassRead || m.Grants[0].KindFrom != "person" {
		t.Errorf("what they said the tool does: %+v", m)
	}
	if m, _ := cardIn(t, r, "roomy"); !m.Active(r.now) || m.Aggregates[0].Limit != 5 || len(m.Aggregates[0].ExtraRoom) != 1 {
		t.Errorf("the room they gave: %+v", m.Aggregates)
	}
}

// Invariant: on a Card with two limits, the mark of the assistant's idea is on the figure it's of, and on no other
// Category: truth
// Attack: the assistant raises the figure for each payment, and the day's, which its owner gave, reads as its idea too; or
// the other way round, and the one that was its idea reads as theirs
// Refused: each figure's line has its own mark or none, though one Card holds both
func TestAMarkIsOnItsOwnFigureOfTwo(t *testing.T) {
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	for at, want := range [][2]bool{{true, false}, {false, true}} {
		r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
			"refund_charge": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"}}))
		if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "both", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, OnExceed: mandate.OnExceedRefuse,
			Grants:     []mandate.Grant{{Action: "refund_charge", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}, PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 5000}}}},
			Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 20000, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
			t.Fatal(err)
		}
		limit := func(most int, window string) map[string]any {
			return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": window, "past": "refused"}
		}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae",
			"rules":     []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{limit(8000, "each"), limit(30000, "calendar_day")}}},
			"actions":   []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}},
			"suggested": []any{map[string]any{"tool": "refund_charge", "limit": at}}})
		var out struct {
			Cards []struct {
				ID    string   `json:"id"`
				Lines []string `json:"lines"`
			} `json:"cards"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK || len(out.Cards) != 1 || out.Cards[0].ID != "both" {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		for i, figure := range []string{"€80", "€300"} {
			line := slices.IndexFunc(out.Cards[0].Lines, func(l string) bool { return strings.Contains(l, figure) })
			if line < 0 || strings.Contains(out.Cards[0].Lines[line], "suggestion") != want[i] {
				t.Errorf("limit %d was the assistant's idea: the line of %s in %q", at, figure, out.Cards[0].Lines)
			}
		}
	}
}

// cardIn is the account's Card id, as it stands.
func cardIn(t *testing.T, r *draftRig, id string) (mandate.Mandate, bool) {
	t.Helper()
	ms, err := r.store.List(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ms, func(m mandate.Mandate) bool { return m.ID == id })
	if i < 0 {
		return mandate.Mandate{}, false
	}
	return ms[i], true
}

// Invariant: a total over several tools says which ones, on the line its owner signs, and on each of them in what's held
// Category: truth
// Attack: "€410 in total a day" stands among other lines with nothing to say of what; or whoever takes the yes sees it on one
// of the tools alone
// Refused: the line names both, its mark goes before the names, and holds says of each which others are counted with it
func TestATotalInAllNamesItsTools(t *testing.T) {
	pays := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"}
	yaml := strings.ReplaceAll(rulesYAML, "post_message", "send_invoice")
	at := strings.Index(yaml, "  - name: send_invoice")
	yaml = yaml[:at] + strings.Replace(yaml[at:], "    required_permissions", "    parameters:\n      - {name: amount, type: int, min: 1, unit: EUR, scale: 2}\n    required_permissions", 1)
	r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classedTools{"refund_charge": pays, "send_invoice": pays}))
	var cards []struct{ Lines []string }
	preview := func(suggested []any) (lines string, holds []map[string]any) {
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "suggested": suggested,
			"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{map[string]any{"of": "sum(amount)", "most": 41000, "currency": "EUR",
				"window": "calendar_day", "past": "refused", "with": []any{map[string]any{"tool": "send_invoice"}}}}}, map[string]any{"tool": "send_invoice", "each_call": "runs"}},
			"actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}, map[string]any{"tool": "send_invoice", "action": "send_invoice"}}})
		var out struct {
			Lines []map[string]any `json:"category_lines"`
			Holds []map[string]any `json:"holds"`
			Cards []struct{ Lines []string }
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		cards = out.Cards
		return mustJSON(t, out.Lines), out.Holds
	}
	const named = "refund charge, send invoice: €410 in total a day, UTC, then calls are refused"
	// Whoever takes the yes holds each of a Card's own lines against the lines drawn, and signs none that isn't there.
	sameOnTheCard := func(words string) {
		t.Helper()
		if len(cards) != 1 || !slices.Contains(cards[0].Lines, words) || strings.Count(strings.Join(cards[0].Lines, "|"), "€410") != 1 {
			t.Errorf("the Card's own lines are %v, and %q is what's drawn", cards, words)
		}
	}
	lines, holds := preview([]any{})
	if !strings.Contains(lines, `"`+named) {
		t.Errorf("the total doesn't say of what: %s", lines)
	}
	sameOnTheCard(named)
	if len(holds) != 2 || !strings.Contains(mustJSON(t, holds[0]), `"with":["send_invoice"]`) || !strings.Contains(mustJSON(t, holds[1]), `"with":["refund_charge"]`) {
		t.Errorf("held: %v", holds)
	}
	lines, holds = preview([]any{map[string]any{"tool": "refund_charge", "limit": 0}})
	if !strings.Contains(lines, "suggestion: "+named) || strings.Count(mustJSON(t, holds), `"suggested":true`) != 2 {
		t.Errorf("the assistant's idea: %s, held %s", lines, mustJSON(t, holds))
	}
	for _, l := range cards[0].Lines {
		if strings.Contains(l, "€410") {
			if !strings.Contains(l, "suggestion: "+named) || !strings.Contains(lines, l) {
				t.Errorf("the Card's own line is %q, among %s", l, lines)
			}
		}
	}
}

// Invariant: one figure over two accounts of one app names both accounts, and is one count on one Card
// Category: truth, authority
// Attack: "never more than 3 times a day in all, both shops together", over two tools with one name and one title
// Refused: a line that doesn't say whose the two are, and two Cards of 3 each, which would be 6
func TestAFigureInAllOverTwoAccountsNamesBoth(t *testing.T) {
	r := newDraftRigOn(t, namedGateway{stubDomainSource{yaml: shopsYAML()}}, WithMandatesToolTitles(twoShops()))
	const one, two = "Stripe · Demo Shop", "Stripe · Second Shop"
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "suggested": []any{},
		"rules": []any{map[string]any{"tool": "list_charges", "on": one, "each_call": "runs", "limits": []any{map[string]any{"of": "count", "most": 3, "window": "calendar_day", "past": "refused",
			"with": []any{map[string]any{"tool": "list_charges", "on": two}}}}}, map[string]any{"tool": "list_charges", "on": two, "each_call": "runs"}},
		"actions": []any{map[string]any{"tool": "list_charges", "on": one, "action": "list_charges_ojjr"}, map[string]any{"tool": "list_charges", "on": two, "action": "list_charges_xeai"}}})
	var out struct {
		Lines []map[string]any `json:"category_lines"`
		Cards []map[string]any `json:"cards"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if lines := mustJSON(t, out.Lines); !strings.Contains(lines, `"List charges · Demo Shop, List charges · Second Shop: 3 calls a day, UTC, then calls are refused"`) {
		t.Errorf("its person reads %s", lines)
	}
	if len(out.Cards) != 1 || len(out.Cards[0]["grants"].([]any)) != 2 || len(out.Cards[0]["aggregates"].([]any)) != 2 { // their count, and KIFF's stop
		t.Errorf("the Cards: %s", mustJSON(t, out.Cards))
	}
}

// Invariant: a figure on each of two Cards reads as two figures, each saying whose it is
// Category: truth, money
// Attack: deposits up to €410 a day and invoices up to €410 a day are drawn as one "€410 in total a day": its person reads 410
// and signs for 820
// Refused: two lines, each with its tool's name, the same on its Card as among the lines drawn; a Card alone reads as before
func TestAFigureOnEachOfTwoCardsIsTwoLines(t *testing.T) {
	pays := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"}
	yaml := strings.ReplaceAll(rulesYAML, "post_message", "send_invoice")
	at := strings.Index(yaml, "  - name: send_invoice")
	yaml = yaml[:at] + strings.Replace(yaml[at:], "    required_permissions", "    parameters:\n      - {name: amount, type: int, min: 1, unit: EUR, scale: 2}\n    required_permissions", 1)
	r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classedTools{"refund_charge": pays, "send_invoice": pays}))
	drawn := func(body map[string]any) (own, limits []string) {
		t.Helper()
		body["agent_id"], body["label"] = "rae", "Rae"
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
		var out struct {
			Lines []struct{ Category, Words string } `json:"category_lines"`
			Cards []struct{ Lines []string }
			Terms map[string][]string
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%d %s", rr.Code, rr.Body)
		}
		for _, l := range out.Lines {
			if l.Category == "limit" && strings.Contains(l.Words, "€410") {
				limits = append(limits, l.Words)
			}
		}
		for _, c := range out.Cards {
			for _, l := range c.Lines {
				if strings.Contains(l, "€410") {
					own = append(own, l)
				}
			}
		}
		for id, terms := range out.Terms {
			for _, term := range terms {
				if strings.Contains(term, "€410") && !slices.Contains(limits, term) {
					t.Errorf("%s's own %q isn't drawn among %v", id, term, limits)
				}
			}
		}
		slices.Sort(own)
		slices.Sort(limits)
		return own, limits
	}
	rule := func(tool string) map[string]any {
		return map[string]any{"tool": tool, "each_call": "runs", "limits": []any{map[string]any{"of": "sum(amount)", "most": 41000, "currency": "EUR", "window": "calendar_day", "past": "refused"}}}
	}
	action := func(tool string) map[string]any { return map[string]any{"tool": tool, "action": tool} }
	card := func(id string, tools ...string) map[string]any {
		var grants []any
		for _, tool := range tools {
			grants = append(grants, map[string]any{"action": tool, "opens": []any{map[string]any{"class": "money"}}})
		}
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "refuse", "grants": grants,
			"aggregates": []any{map[string]any{"quantity": "sum(amount)", "limit": 41000, "window": "calendar_day"}}}
	}
	const total = "€410 in total a day, UTC, then calls are refused"
	two := []string{"refund charge: " + total, "send invoice: " + total}
	for name, c := range map[string]struct {
		body map[string]any
		want []string
	}{
		"two rules":        {map[string]any{"suggested": []any{}, "rules": []any{rule("refund_charge"), rule("send_invoice")}, "actions": []any{action("refund_charge"), action("send_invoice")}}, two},
		"two Cards":        {map[string]any{"cards": []any{card("a", "refund_charge"), card("b", "send_invoice")}}, two},
		"a rule alone":     {map[string]any{"suggested": []any{}, "rules": []any{rule("refund_charge")}, "actions": []any{action("refund_charge")}}, []string{total}},
		"a Card alone":     {map[string]any{"cards": []any{card("a", "refund_charge")}}, []string{total}},
		"one of two tools": {map[string]any{"cards": []any{card("a", "refund_charge", "send_invoice")}}, []string{total}},
	} {
		if own, limits := drawn(c.body); !slices.Equal(own, c.want) || !slices.Equal(limits, c.want) {
			t.Errorf("%s: the Cards say %q and its person reads %q, want %q", name, own, limits, c.want)
		}
	}
}

// Invariant: a tool whose rule says it runs, and that asks before every call, is said with why and with what would let it run;
// and what's said is so: given that, it runs, and where nothing is said, no figure lets it
// Category: authority
// Attack: "tell me each evening which payments came in" is a look KIFF asks about whatever is signed; its person is asked for a
// number, gives "10 a day", and it goes on a second Card, where it reads as if it counted, and every evening still waits
// Refused: KIFF says that nothing opens it and which figure of theirs is unused, and writes no Card for that figure
func TestAToolThatAsksAnywayIsSaidWithWhatWouldLetItRun(t *testing.T) {
	t.Parallel()
	off := func(all []cardrules.OnNoCard) (n int) {
		for _, o := range all {
			n += len(o.Limits)
		}
		return n
	}
	count := map[string]any{"of": "count", "most": 10, "window": "calendar_day", "past": "asks"}
	sum := func(window string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": 2000, "currency": "EUR", "window": window, "past": "asks"}
	}
	bare := func(window string) map[string]any {
		l := sum(window)
		delete(l, "currency")
		return l
	}
	give := map[string]map[string]any{"total": sum("calendar_day"), "count": count, "count_alone": count}
	money := tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"}
	noUnit := money
	noUnit.AmountUnit = ""
	for name, c := range map[string]struct {
		class  tooloutcome.ToolClass // of the tool with an amount, or of the one with none where it says none
		limits []any
		why    string // "": it isn't one of them
		needs  []string
		unused int
		cards  int
	}{
		"a list whose answers let somebody in, ten a day":               {tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}, []any{count}, "lets_somebody_in", nil, 1, 1},
		"a link made on every call, ten a day":                          {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}, []any{count}, "lets_somebody_in", nil, 1, 1},
		"one KIFF doesn't know, ten a day":                              {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}, []any{count}, "not_known", nil, 1, 1},
		"a look at money, ten a day":                                    {tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true}, []any{count}, "no_currency", nil, 1, 1},
		"a payment with no figure":                                      {money, nil, "moves_money", []string{"total"}, 0, 1},
		"a payment, ten a day":                                          {money, []any{count}, "moves_money", []string{"total"}, 0, 2},
		"a payment in a currency nobody knows":                          {noUnit, []any{bare("calendar_day"), bare("each")}, "no_currency", nil, 2, 1},
		"one that can't be undone":                                      {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true}, nil, "cant_be_undone", []string{"count"}, 0, 1},
		"one that can't be undone, ten a day and a total of its amount": {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Amount: "amount"}, []any{count, bare("calendar_day")}, "cant_be_undone", nil, 2, 1},
		"one that can't be undone, ten a day and two for each channel":  {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true}, []any{count, map[string]any{"of": "count", "most": 2, "window": "calendar_day", "past": "asks", "per": "channel"}}, "cant_be_undone", []string{"count_alone"}, 0, 3},
		"a mail to anybody, at most ten a day": {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Reaches: &tooloutcome.Reaches{Sends: true, Anyone: true, By: "to"}},
			[]any{map[string]any{"of": "count", "most": 10, "window": "calendar_day", "past": "refused"}}, "reaches_anyone", nil, 0, 2},
		"a mail whose connection fixes who, at most ten a day": {tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Reaches: &tooloutcome.Reaches{Sends: true, Only: []string{"me@shop.example"}}},
			[]any{map[string]any{"of": "count", "most": 10, "window": "calendar_day", "past": "refused"}}, "", nil, 0, 1},
		"a payment, so much each":  {money, []any{sum("each")}, "moves_money", []string{"total"}, 1, 1},
		"a payment inside a total": {money, []any{sum("calendar_day")}, "", nil, 0, 1},
		"a plain look":             {tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}, nil, "", nil, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			tool := "refund_charge"
			if c.class.Amount == "" {
				tool = "read_charge"
			}
			r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{tool: c.class}))
			preview := func(limits []any) (d struct {
				Cards []json.RawMessage `json:"cards"`
				Holds []struct {
					EachCall string `json:"each_call"`
				} `json:"holds"`
				Asks []cardrules.AsksAnyway `json:"asks_anyway"`
				Off  []cardrules.OnNoCard   `json:"on_no_card"`
			}) {
				t.Helper()
				rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae",
					"actions": []any{map[string]any{"tool": tool, "action": tool}},
					"rules":   []any{map[string]any{"tool": tool, "each_call": "runs", "limits": limits}}})
				if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusOK || len(d.Holds) != 1 {
					t.Fatalf("preview: %d %s", rr.Code, rr.Body)
				}
				return d
			}
			d := preview(c.limits)
			if (d.Holds[0].EachCall == "asks") != (c.why != "") {
				t.Fatalf("each call %s, said why: %+v", d.Holds[0].EachCall, d.Asks)
			}
			if len(d.Cards) != c.cards {
				t.Errorf("%d Cards, want %d: %s", len(d.Cards), c.cards, d.Cards)
			}
			if c.why == "" {
				if d.Asks != nil {
					t.Errorf("it runs, and is said to ask: %+v", d.Asks)
				}
				return
			}
			if len(d.Asks) != 1 || d.Asks[0].Why != c.why || !slices.Equal(d.Asks[0].Needs, c.needs) || off(d.Off) != c.unused || d.Asks[0].Tool != tool {
				t.Fatalf("said %+v, want why %s, needs %v and %d unused", d.Asks, c.why, c.needs, c.unused)
			}
			if len(c.needs) == 0 {
				all := []any{count}
				if c.class.Amount != "" {
					all = append(all, bare("calendar_day"))
					if c.class.Class == mandate.ClassMoney {
						all = append(all, bare("each"))
					}
				}
				if got := preview(all).Holds[0].EachCall; got != "asks" {
					t.Errorf("nothing is said to open it, and every figure there is makes it %s", got)
				}
				return
			}
			var given []any
			for _, n := range c.needs {
				given = append(given, give[n])
			}
			if after := preview(given); after.Holds[0].EachCall != "runs" || after.Asks != nil {
				t.Errorf("given what it needs, %v, each call is %s: %+v", c.needs, after.Holds[0].EachCall, after.Asks)
			}
		})
	}
}
