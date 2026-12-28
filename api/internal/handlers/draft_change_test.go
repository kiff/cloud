package handlers

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// changeRig is a taf at work, by the rules its owner signed: a refund asks past 135 in a day and is refused past 410, a look runs,
// and a message asks.
type changeRig struct {
	*draftRig
	t     *testing.T
	tools classedTools
	src   *stubDomainSource
}

func newChangeRig(t *testing.T) *changeRig {
	t.Helper()
	tools := classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"move_stock":    tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}
	src := &stubDomainSource{yaml: rulesYAML}
	r := &changeRig{draftRig: newDraftRigOn(t, src, WithMandatesToolTitles(tools)), t: t, tools: tools, src: src}
	body := map[string]any{"agent_id": "rae", "label": "Rae", "actions": r.actions()[:3], "rules": []any{
		map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{euros(13500, "asks"), euros(41000, "refused")}},
		map[string]any{"tool": "read_charge", "each_call": "runs"},
		map[string]any{"tool": "post_message", "each_call": "asks"},
	}}
	code, shown := r.post(admin(), "/v1/me/agent-drafts/preview", body)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, shown)
	}
	body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
	if code, out := r.post(admin(), "/v1/me/agent-drafts", body); code != http.StatusCreated || out["status"] != "confirmed" {
		t.Fatalf("%d %v", code, out)
	}
	return r
}

func euros(most int, past string) map[string]any {
	return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": "calendar_day", "past": past}
}

func (r *changeRig) actions() []any {
	var out []any
	for _, a := range []string{"refund_charge", "read_charge", "post_message", "move_stock"} {
		out = append(out, map[string]any{"tool": a, "on": "Shop", "action": a})
	}
	return out
}

func (r *changeRig) post(by auth.Identity, path string, body map[string]any) (int, map[string]any) {
	r.t.Helper()
	send := doApproved
	if by.APIKey {
		send = do // an agent's key signs nothing
	}
	rr := send(r.t, r.mux, by, http.MethodPost, path, body)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

// ask is change as Coach's key sends it.
func (r *changeRig) ask(path string, change map[string]any) (int, map[string]any) {
	r.t.Helper()
	return r.post(agentKey("setup-agent", ""), path, map[string]any{"agent_id": "rae", "label": "Rae", "change": change, "actions": r.actions()})
}

// inForce is each Card's revisions, by its tools and what happens past its limits.
func (r *changeRig) inForce() map[string]string {
	out := map[string]string{}
	ms, _ := r.store.List(context.Background(), "t1")
	for _, m := range ms {
		if !m.Active(r.now) {
			continue
		}
		key := m.OnExceed
		for _, g := range m.Grants {
			key = g.Action + " " + key
		}
		for _, a := range m.Aggregates {
			if a.Quantity.Kind == mandate.KindSum {
				key += " " + mustJSON(r.t, a.Limit)
			}
		}
		out[key] = m.ID + "@" + mustJSON(r.t, m.Revision)
	}
	return out
}

const hundred = `{"put":[{"tool":"refund_charge","limits":[{"of":"sum(amount)","most":10000,"currency":"EUR","window":"calendar_day","past":"asks"}]}]}`

func asChange(t *testing.T, s string) (out map[string]any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Invariant: a change signs what its owner asked for, and every Card nobody mentioned keeps its signature and its count
// Category: money, the yes
// Attack: "ask me past 100, not 135" is sent as a change, and the 410, the look or the message is written again with it; or the
// answer that Coach reads says one thing and the draft holds another; or whose idea a figure was is said of one that stays
// Refused: one Card revised, by the id it has; the preview's rules, lines and digest are the draft's; the other figure isn't marked
func TestAChangeSignsWhatItNames(t *testing.T) {
	r := newChangeRig(t)
	before := r.inForce()
	change := asChange(t, hundred)
	code, shown := r.ask("/v1/me/agent-drafts/preview", change)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, shown)
	}
	rules := mustJSON(t, shown["rules"])
	if want := `[{"each_call":"asks","tool":"post_message"},{"each_call":"runs","tool":"read_charge"},{"each_call":"runs","limits":[{"currency":"EUR","most":10000,"of":"sum(amount)","past":"asks","window":"calendar_day"},{"currency":"EUR","most":41000,"of":"sum(amount)","past":"refused","window":"calendar_day"}],"tool":"refund_charge"}]`; rules != want {
		t.Errorf("the whole list:\n%s\nwant\n%s", rules, want)
	}
	if got := mustJSON(t, shown["stays"]); got != `[{"each_call":true,"kept":true,"limits":[]},{"each_call":true,"kept":true,"limits":[]},{"each_call":true,"kept":true,"limits":[1]}]` {
		t.Errorf("what stays: %s", got)
	}
	if len(jsonObjects(shown["cards"])) != 1 || shown["not_connected"] != nil || shown["left_out"] != nil || shown["from"] == "" {
		t.Errorf("the answer: %v", shown)
	}

	change["from"] = shown["from"]
	code, draft := r.ask("/v1/me/agent-drafts", change)
	if code != http.StatusCreated || draft["revision"] != true || mustJSON(t, draft["rules"]) != rules || draft["rules_digest"] != shown["rules_digest"] ||
		mustJSON(t, draft["category_lines"]) != mustJSON(t, shown["category_lines"]) || mustJSON(t, draft["widens"]) != mustJSON(t, shown["widens"]) {
		t.Fatalf("the draft: %d %v\nshown %v", code, draft, shown)
	}
	id := draft["id"].(string)
	for what, mark := range map[string]map[string]any{"the other figure": {"tool": "refund_charge", "limit": 1}, "that it runs": {"tool": "refund_charge"}, "the look": {"tool": "read_charge"}} {
		if code, out := r.post(admin(), "/v1/me/agent-drafts/"+id+"/complete", map[string]any{"version": draft["version"], "suggested": []any{mark}}); code != http.StatusBadRequest || !strings.Contains(jsonStr(out["error"]), "stays as its owner signed it") {
			t.Errorf("%s said to be the assistant's idea: %d %v", what, code, out)
		}
	}
	code, marked := r.post(admin(), "/v1/me/agent-drafts/"+id+"/complete", map[string]any{"version": draft["version"], "suggested": []any{map[string]any{"tool": "refund_charge", "limit": 0},
		map[string]any{"tool": "refund_charge", "limit": 1, "words": "never more than 410 a day"}}}) // what they typed of the one that stays
	if code != http.StatusOK {
		t.Fatalf("complete: %d %v", code, marked)
	}
	if code, out := r.post(admin(), "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": marked["version"]}); code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, out)
	}
	after := r.inForce()
	if len(after) != len(before) {
		t.Fatalf("in force %v, before %v", after, before)
	}
	for what, at := range before {
		if !strings.Contains(what, "13500") && after[what] != at {
			t.Errorf("%q was %s and is %q", what, at, after[what])
		}
	}
	if was, is := before["refund_charge owner 13500"], after["refund_charge owner 10000"]; is == "" || strings.Split(is, "@")[0] != strings.Split(was, "@")[0] {
		t.Errorf("the figure that moved: %q, was %q", is, was)
	}
}

// Invariant: a change is made on what its owner was shown, and what can't be made as it was said draws no card
// Category: the yes, truth
// Attack: the rules move between the preview and the draft, and the yes signs a list nobody read; a draft says over nothing what it
// was read over; whole rules and a change come together; an agent with no rules gets the few that a change says
// Refused: 409 rules_moved, and nothing is drafted; 400; 409; each fault of a change by its name, at once
func TestAChangeIsMadeOnWhatWasRead(t *testing.T) {
	r := newChangeRig(t)
	_, shown := r.ask("/v1/me/agent-drafts/preview", asChange(t, hundred))
	from := shown["from"]
	change := asChange(t, hundred)
	if code, out := r.ask("/v1/me/agent-drafts", change); code != http.StatusBadRequest || out["error"] != "from_missing" {
		t.Errorf("a draft that doesn't say: %d %v", code, out)
	}
	// Another change is signed meanwhile.
	away := asChange(t, `{"away":[{"tool":"read_charge"}]}`)
	away["from"] = from
	code, draft := r.ask("/v1/me/agent-drafts", away)
	if code != http.StatusCreated || len(jsonObjects(draft["cards"])) != 0 || count(draft["retires"]) != 1 {
		t.Fatalf("a tool away: %d %v", code, draft)
	}
	id := draft["id"].(string)
	_, marked := r.post(admin(), "/v1/me/agent-drafts/"+id+"/complete", map[string]any{"version": draft["version"], "suggested": []any{}})
	if code, out := r.post(admin(), "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": marked["version"]}); code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, out)
	}
	change["from"] = from
	for _, path := range []string{"/v1/me/agent-drafts", "/v1/me/agent-drafts/preview"} {
		if code, out := r.ask(path, change); code != http.StatusConflict || out["error"] != "rules_moved" {
			t.Errorf("%s over rules that moved: %d %v", path, code, out)
		}
	}
	for what, c := range map[string]struct {
		change string
		code   int
		err    string
		named  []string
	}{
		"two things that aren't there": {`{"away":[{"tool":"read_charge"},{"tool":"refund_charge","limit":{"of":"count","window":"rolling_1h","past":"asks"}}]}`, http.StatusUnprocessableEntity, "rules_not_held", []string{"not_there", "not_there"}},
		"a figure KIFF can't hold":     {`{"put":[{"tool":"refund_charge","limits":[{"of":"sum(amount)","most":-1,"currency":"EUR","window":"calendar_day","past":"asks"}]}]}`, http.StatusUnprocessableEntity, "rules_not_held", []string{""}},
		"what's in force already":      {`{"put":[{"tool":"post_message","each_call":"asks"}]}`, http.StatusConflict, "nothing_to_sign", nil},
		"nothing at all":               {`{}`, http.StatusConflict, "nothing_to_sign", nil},
	} {
		code, out := r.ask("/v1/me/agent-drafts/preview", asChange(t, c.change))
		var named []string
		for _, p := range jsonObjects(out["problems"]) {
			named = append(named, jsonStr(p["code"]))
		}
		if code != c.code || out["error"] != c.err || !slices.Equal(named, c.named) {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	both := map[string]any{"agent_id": "rae", "label": "Rae", "change": asChange(t, hundred), "rules": []any{map[string]any{"tool": "read_charge", "each_call": "runs"}}, "actions": r.actions()}
	if code, out := r.post(agentKey("setup-agent", ""), "/v1/me/agent-drafts/preview", both); code != http.StatusBadRequest || out["error"] != "rules_alone" {
		t.Errorf("rules beside a change: %d %v", code, out)
	}
	if code, out := r.post(agentKey("setup-agent", ""), "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "kai", "label": "Kai", "change": asChange(t, hundred), "actions": r.actions()}); code != http.StatusConflict || out["error"] != "no_rules_yet" {
		t.Errorf("an agent with none: %d %v", code, out)
	}
}

// Invariant: a tool whose app isn't connected now stays on its Card as it was signed, whatever else changes there
// Category: the yes
// Attack: "it may write by itself" can't be signed since the look beside it is of an app that's signed out; or the look goes with no
// word; or somebody's draft puts a tool that's no tool of the account's on a Card
// Refused: its grant is written again to the letter, the answer names it, and one that wasn't there isn't taken
func TestAChangeBesideAnAppThatIsGone(t *testing.T) {
	r := newChangeRig(t)
	delete(r.tools, "read_charge")
	r.src.yaml = strings.Replace(rulesYAML, "  - name: read_charge\n", "  - name: read_gone\n", 1)
	change := asChange(t, `{"put":[{"tool":"post_message","each_call":"runs"}]}`)
	code, shown := r.ask("/v1/me/agent-drafts/preview", change)
	if code != http.StatusOK || mustJSON(t, shown["not_connected"]) != `["read_charge"]` {
		t.Fatalf("%d %v", code, shown)
	}
	change["from"] = shown["from"]
	code, draft := r.ask("/v1/me/agent-drafts", change)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, draft)
	}
	if got := mustJSON(t, draft["not_connected"]); got != `["read_charge"]` {
		t.Errorf("the draft that its card is drawn from: not_connected %s", got)
	}
	// It gives more, and the preview says so with the very lines that stand above the yes.
	if len(jsonObjects(shown["widens"])) == 0 || mustJSON(t, draft["widens"]) != mustJSON(t, shown["widens"]) {
		t.Errorf("above the yes: %v, and in the preview %v", draft["widens"], shown["widens"])
	}
	id := draft["id"].(string)
	code, marked := r.post(admin(), "/v1/me/agent-drafts/"+id+"/complete", map[string]any{"version": draft["version"], "suggested": []any{map[string]any{"tool": "post_message"}}})
	if code != http.StatusOK {
		t.Fatalf("complete: %d %v", code, marked)
	}
	if code, out := r.post(admin(), "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": marked["version"]}); code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, out)
	}
	if after := r.inForce(); after["read_charge post_message owner"] == "" && after["post_message read_charge owner"] == "" {
		t.Errorf("in force: %v", after)
	}
	c := card("another", "kai")
	c["grants"].([]map[string]any)[0]["action"] = "read_charge"
	if code, _ := r.submit(admin(), map[string]any{"agent_id": "kai", "label": "Kai", "cards": []any{c}}); code != http.StatusBadRequest {
		t.Errorf("a tool that's none of the account's, on a new Card: %d", code)
	}
}

// The two locks of it, each by itself: what's written again is all of what was signed, and what isn't the very same isn't carried.
func TestAGoneToolsGrantIsCarriedToTheLetter(t *testing.T) {
	gone := cardrules.From{Gone: func(action string) bool { return action == "look" }}
	signed := mandate.Mandate{Grants: []mandate.Grant{{Action: "write"}, {Action: "look", Kind: "write", KindFrom: "owner",
		Opens: []mandate.Opening{{Class: "irreversible", Argument: "status", Value: "sent"}}}}}
	c := contract.Card{Grants: []contract.CardGrant{{Action: "look"}, {Action: "write", Kind: "delete"}}}
	if tool := carryGone(&c, gone, signed); tool != "" {
		t.Fatalf("it says that %q wasn't there", tool)
	}
	want := []contract.CardGrant{{Action: "look", Kind: "write", KindFrom: "owner",
		Opens: []contract.CardOpening{{Class: "irreversible", Argument: "status", Value: "sent"}}}, {Action: "write", Kind: "delete"}}
	if !reflect.DeepEqual(c.Grants, want) {
		t.Errorf("written again as %+v, want %+v", c.Grants, want)
	}
	c = contract.Card{Grants: []contract.CardGrant{{Action: "look"}}}
	if tool := carryGone(&c, gone, mandate.Mandate{Grants: []mandate.Grant{{Action: "write"}}}); tool != "look" {
		t.Errorf("one that wasn't signed: %q", tool)
	}

	r := newChangeRig(t)
	delete(r.tools, "read_charge")
	r.src.yaml = strings.Replace(rulesYAML, "  - name: read_charge\n", "  - name: read_gone\n", 1)
	ms, _ := r.store.List(context.Background(), "t1")
	at := slices.IndexFunc(ms, func(m mandate.Mandate) bool {
		return m.Active(r.now) && slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Action == "read_charge" })
	})
	if at < 0 {
		t.Fatal("no Card in force has the look")
	}
	grants := func(more map[string]any) (out []any) {
		for _, g := range ms[at].Grants {
			one := map[string]any{"action": g.Action}
			if g.Action == "read_charge" {
				maps.Copy(one, more)
			}
			out = append(out, one)
		}
		return out
	}
	draft := func(more map[string]any) (int, map[string]any) {
		return r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": ms[at].ID, "subject": "rae", "domain": "gateway",
			"grants": grants(more), "aggregates": []any{map[string]any{"quantity": "count", "limit": 7, "window": "calendar_day"}}}}})
	}
	for what, more := range map[string]map[string]any{
		"with a kind nobody signed": {"kind": "write"},
		"with something opened":     {"opens": []any{map[string]any{"class": "irreversible"}}},
	} {
		if code, out := draft(more); code != http.StatusBadRequest || !strings.Contains(mustJSON(t, out), "read_charge") {
			t.Errorf("%s: %d %v", what, code, out)
		}
	}
	if code, out := draft(nil); code >= http.StatusBadRequest {
		t.Errorf("the very same: %d %v", code, out)
	}
}

// Invariant: what an owner signed before is said to stay, also where whoever drafts sends every rule again
// Category: the yes
// Attack: "ask me past 100, not 135", said in a new chat, is sent with all the rules; the 410 that nobody mentioned then reads as an
// idea of the assistant's, since nobody typed it in that chat; or the 100 is called one that stays; or a first draft says so
// Refused: the preview and the draft name what's the same as in force and nothing else, in the rules' order; a mark on it is still
// taken from whoever sends one today
func TestWhatStaysIsSaidOfRulesSentWhole(t *testing.T) {
	r := newChangeRig(t)
	send := func(agent, path string, asks int, wait string) (int, map[string]any) {
		look := map[string]any{"tool": "read_charge", "each_call": "runs"}
		message := map[string]any{"tool": "post_message", "each_call": "asks"}
		if wait != "" {
			message["wait"] = wait
		}
		return r.post(agentKey("setup-agent", ""), path, map[string]any{"agent_id": agent, "label": "Rae", "actions": r.actions()[:3], "rules": []any{message,
			map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{euros(41000, "refused"), euros(asks, "asks")}}, look}})
	}
	const want = `[{"each_call":true,"limits":[]},{"each_call":true,"limits":[0]},{"each_call":true,"limits":[]}]`
	code, shown := send("rae", "/v1/me/agent-drafts/preview", 10000, "")
	if code != http.StatusOK || mustJSON(t, shown["stays"]) != want {
		t.Fatalf("the preview: %d, stays %s", code, mustJSON(t, shown["stays"]))
	}
	code, draft := send("rae", "/v1/me/agent-drafts", 10000, "")
	if code != http.StatusCreated || mustJSON(t, draft["stays"]) != want {
		t.Fatalf("the draft: %d, stays %s", code, mustJSON(t, draft["stays"]))
	}
	id := draft["id"].(string)
	if code, out := r.post(admin(), "/v1/me/agent-drafts/"+id+"/complete", map[string]any{"version": draft["version"], "suggested": []any{map[string]any{"tool": "refund_charge", "limit": 0}, map[string]any{"tool": "read_charge"}}}); code != http.StatusOK || mustJSON(t, out["stays"]) != want {
		t.Errorf("marked as today: %d %v", code, out)
	}
	if code, out := send("rae", "/v1/me/agent-drafts/preview", 10000, "2h"); code != http.StatusOK || !strings.HasPrefix(mustJSON(t, out["stays"]), `[{"each_call":false,`) {
		t.Errorf("a question that waits for another time: %d, stays %s", code, mustJSON(t, out["stays"]))
	}
	if code, out := send("kai", "/v1/me/agent-drafts/preview", 10000, ""); code != http.StatusOK || out["stays"] != nil {
		t.Errorf("an agent with nothing in force: %d, stays %s", code, mustJSON(t, out["stays"]))
	}
}

// Invariant: what stays is KIFF's own word, from the Cards in force, and never its caller's
// Category: the yes
// Attack: whoever drafts says inside its actions that every rule stays, or that KIFF kept it, so that a figure of the assistant's
// reads as one its owner signed: on an agent with Cards, on one with none, and on a change that says what changes
// Refused: the preview and the draft say what KIFF read, and nothing where nothing is in force
func TestWhatStaysIsNeverTheCallersWord(t *testing.T) {
	r := newChangeRig(t)
	said := func(n int) (out []any) {
		for _, a := range r.actions()[:n] {
			one := map[string]any{"stays": map[string]any{"each_call": true, "limits": []int{0, 1}, "kept": true}}
			maps.Copy(one, a.(map[string]any))
			out = append(out, one)
		}
		return out
	}
	rules := []any{map[string]any{"tool": "post_message", "each_call": "runs"},
		map[string]any{"tool": "refund_charge", "each_call": "runs", "limits": []any{euros(99900, "refused"), euros(9900, "asks")}}, map[string]any{"tool": "read_charge", "each_call": "runs"}}
	inForce := map[string]any{"agent_id": "rae", "label": "Rae", "actions": said(3), "rules": rules}
	first := map[string]any{"agent_id": "kai", "label": "Kai", "actions": said(3), "rules": rules}
	_, shown := r.ask("/v1/me/agent-drafts/preview", asChange(t, hundred))
	change := asChange(t, hundred)
	change["from"] = shown["from"]
	for name, c := range map[string]struct {
		body map[string]any
		want string // "null": nothing is said of what stays
	}{
		"rules sent whole, with Cards in force": {inForce, `[{"each_call":false,"limits":[]},{"each_call":true,"limits":[]},{"each_call":true,"limits":[]}]`},
		"a first draft":                         {first, "null"},
		"a change that says what changes": {map[string]any{"agent_id": "rae", "label": "Rae", "actions": said(4), "change": change},
			`[{"each_call":true,"kept":true,"limits":[]},{"each_call":true,"kept":true,"limits":[]},{"each_call":true,"kept":true,"limits":[1]}]`},
	} {
		for path, ok := range map[string]int{"/v1/me/agent-drafts/preview": http.StatusOK, "/v1/me/agent-drafts": http.StatusCreated} {
			code, out := r.post(agentKey("setup-agent", ""), path, c.body)
			if code != ok || mustJSON(t, out["stays"]) != c.want {
				t.Errorf("%s, %s: %d, stays %s, want %s", name, path, code, mustJSON(t, out["stays"]), c.want)
			}
			for _, a := range jsonObjects(out["actions"]) {
				if got := mustJSON(t, a["stays"]); c.want == "null" && got != "null" || got == `{"each_call":true,"kept":true,"limits":[0,1]}` {
					t.Errorf("%s, %s: the caller's word stands on %v: %s", name, path, a["tool"], got)
				}
			}
		}
	}
}
