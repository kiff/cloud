package handlers

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: an agent whose Cards were written before KIFF wrote them can be changed, and nothing of theirs that refuses is lost
// Category: money
// Attack: "each call asks" on one Card takes the place of the limits on the Card beside it, so a refund past the figure asks where
// it was refused; the old Cards read as rules before the new ones are signed; a send that such a Card refused goes on asking
// Refused: the limits' Card keeps its id, its figures and that it refuses; nothing moves before the yes; a Card with anything but
// looks past KIFF's own ceiling is never written over, and KIFF's log says which refusal it was, and never what was sent
func TestAnAgentFromBeforeKIFFWroteItsCardsCanBeChanged(t *testing.T) {
	var log bytes.Buffer
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}))
	r.h.logger = slog.New(slog.NewTextHandler(&log, nil))
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	count := mandate.Quantity{Kind: mandate.KindCount}
	refund := func() []mandate.Grant {
		return []mandate.Grant{{Action: "refund_charge", PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 20400}}, Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}}}
	}
	older := func(agent string) []mandate.Mandate {
		return []mandate.Mandate{
			{ID: agent + "-limits", Subject: agent, OnExceed: mandate.OnExceedRefuse, Grants: refund(), Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 40800, Window: mandate.WindowCalendarDay}}},
			{ID: agent + "-asks", Subject: agent, OnExceed: mandate.OnExceedOwner, Grants: refund(), Aggregates: []mandate.Aggregate{{Quantity: count, Window: mandate.WindowCalendarDay}}},
			{ID: agent + "-looks", Subject: agent, OnExceed: mandate.OnExceedRefuse, Grants: []mandate.Grant{{Action: "read_charge"}}, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}},
		}
	}
	issue := func(ms ...mandate.Mandate) {
		t.Helper()
		for _, m := range ms {
			m.TenantID, m.Domain = "t1", gatewayDomain
			if err := r.store.Issue(t.Context(), m, "owner"); err != nil {
				t.Fatal(err)
			}
		}
	}
	limit := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(amount)", "most": most, "currency": "EUR", "window": window, "past": "refused"}
	}
	rules := func(looks bool) map[string]any {
		body := map[string]any{"rules": []any{map[string]any{"tool": "refund_charge", "each_call": "asks", "limits": []any{limit(20400, "each"), limit(40800, "calendar_day")}},
			map[string]any{"tool": "post_message", "each_call": "runs"}},
			"actions": []any{map[string]any{"tool": "refund_charge", "action": "refund_charge"}, map[string]any{"tool": "post_message", "action": "post_message"}}}
		if looks {
			body["rules"] = append(body["rules"].([]any), map[string]any{"tool": "read_charge", "each_call": "runs"})
			body["actions"] = append(body["actions"].([]any), map[string]any{"tool": "read_charge", "action": "read_charge"})
		}
		return body
	}
	post := func(path, agent string, body map[string]any) (int, map[string]any) {
		body["agent_id"], body["label"] = agent, "Rae"
		rr := doApproved(t, r.mux, admin(), http.MethodPost, path, body)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	// decides is what the Cards in force say of a refund of so much.
	decides := func(agent string, cents int64) mandate.Outcome {
		t.Helper()
		all, err := r.store.List(t.Context(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		d, err := mandate.Trial(all, mandate.Request{Subject: agent, Domain: gatewayDomain, DomainID: gatewayDomain, Action: "refund_charge", K4: true, Class: mandate.ClassMoney,
			AmountArg: "amount", AmountUnit: "EUR", Parameters: map[string]int64{"amount": cents}}, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), r.now)
		if err != nil {
			t.Fatal(err)
		}
		return d.Outcome
	}
	holds := func(when string) {
		t.Helper()
		if got := decides("rae", 1000); got != mandate.OutcomeOwnerRequired {
			t.Errorf("%s, a refund of 10: %s, want asked", when, got)
		}
		if got := decides("rae", 20500); got != mandate.OutcomePerActionExceeded {
			t.Errorf("%s, a refund of 205: %s, want refused", when, got)
		}
	}
	issue(older("rae")...)
	holds("before")

	body := rules(true)
	code, shown := post("/v1/me/agent-drafts/preview", "rae", body)
	if code != http.StatusOK {
		t.Fatalf("a change to it: %d %v", code, shown)
	}
	holds("shown, and not signed")
	// The figure that said nothing more is said as gone, on the card and to whoever wrote the rules; the limits aren't.
	gone := []string{}
	for _, l := range shown["category_lines"].([]any) {
		if m := l.(map[string]any); m["category"] == goneCategory {
			gone = append(gone, fmtAny(m["words"]))
		}
	}
	if len(gone) != 1 || !strings.Contains(gone[0], "€204") {
		t.Errorf("said to go: %q", gone)
	}
	if left := mustJSON(t, shown["left_out"]); strings.Count(left, `"most"`) != 1 || !strings.Contains(left, `"most":20400,"of":"sum(amount)","past":"asks"`) {
		t.Errorf("left out: %s", left)
	}
	body["openings_digest"], body["suggested"] = shown["openings_digest"], []any{}
	if code, out := post("/v1/me/agent-drafts", "rae", body); code != http.StatusCreated {
		t.Fatalf("signed: %d %v", code, out)
	}
	holds("after")
	in := map[string]mandate.Mandate{}
	all, _ := r.store.List(t.Context(), "t1")
	for _, m := range all {
		if m.Active(r.now) {
			in[m.ID] = m
		}
	}
	if m := in["rae-limits"]; m.OnExceed != mandate.OnExceedRefuse || len(m.Grants) != 1 || len(m.Grants[0].PerAction) != 1 || m.Grants[0].PerAction[0].Max != 20400 || len(m.Aggregates) == 0 || m.Aggregates[0].Limit != 40800 {
		t.Errorf("the limits' Card: %+v", m)
	}
	if m := in["rae-asks"]; len(m.Grants) != 1 || len(m.Grants[0].PerAction) != 0 {
		t.Errorf("the one that asks: %+v", m)
	}
	if m := in["rae-looks"]; m.OnExceed != mandate.OnExceedOwner || !slices.ContainsFunc(m.Aggregates, mandate.Aggregate.Guard) {
		t.Errorf("the looks' Card, which keeps KIFF's own ceiling: %+v", m)
	}

	// A change of one figure reads as that, above anything else, and nothing it leaves alone is called more: neither the ask that stands
	// on another Card, nor the cap, nor KIFF's own stop. Then the ask goes, and what goes by itself is said with how far.
	shows := func(each string, day int) (more []string, first string) {
		t.Helper()
		body := rules(true)
		rule := body["rules"].([]any)[0].(map[string]any)
		rule["each_call"], rule["limits"] = each, []any{limit(20400, "each"), limit(day, "calendar_day")}
		_, preview := post("/v1/me/agent-drafts/preview", "rae", body)
		body["openings_digest"], body["suggested"] = preview["openings_digest"], []any{}
		var out map[string]any
		_, drafted := r.submit(agentKey("setup-agent", ""), body) // by whoever drafts, who can't sign it
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+jsonStr(drafted["id"]), nil)
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || out["status"] != "draft" {
			t.Fatalf("%d a day, each call %s: %d %v, drafted %v", day, each, rr.Code, out["error"], drafted["error"])
		}
		for _, l := range jsonObjects(out["widens"]) {
			more = append(more, jsonStr(l["words"]))
		}
		if len(more) == 0 != (out["confirm_key"] == "window") {
			t.Errorf("%d a day, each call %s: %q, signed with %v", day, each, more, out["confirm_key"])
		}
		return more, jsonStr(jsonObjects(out["category_lines"])[0]["words"])
	}
	more, first := shows("asks", 10000)
	if len(more) != 0 || !strings.Contains(first, "€408 in total a day") || !strings.Contains(first, " → ") || !strings.Contains(first, "€100 in total a day") {
		t.Errorf("one figure goes down: more %q, first %q", more, first)
	}
	if more, _ = shows("asks", 90000); len(more) != 1 || more[0] != "Raises a limit: €408 in total a day → €900 in total a day" {
		t.Errorf("one figure goes up: %q", more)
	}
	if more, _ = shows("runs", 10000); len(more) != 1 || !strings.Contains(more[0], "go by itself, where each call asked you first: €100 in total a day, up to €204 each") {
		t.Errorf("the ask goes: %q", more)
	}

	// What must stay refused, each with a word in the log.
	sends := older("sam")
	sends[2].Grants = append(sends[2].Grants, mandate.Grant{Action: "post_message"})
	both := older("kim")
	both[1].Aggregates = append(both[1].Aggregates, mandate.Aggregate{Quantity: sum, Limit: 9000, Window: mandate.WindowCalendarDay})
	// Three more, by themselves, given today: €204 is what bounds each, and a Card written again without it would keep the three.
	roomed := older("noa")
	roomed[1].Aggregates[0].ExtraRoom = []mandate.RoomGrant{{ID: "r1", Amount: 3, Duration: mandate.RoomUntilDate, At: r.now.Add(-time.Hour), ExpiresAt: r.now.Add(time.Hour), By: "owner", Measure: mandate.MeasureAttempts, Window: mandate.WindowCalendarDay, Location: "UTC"}}
	issue(append(append(sends, both...), roomed...)...)
	for agent, why := range map[string]string{"sam": "a Card that refuses more than looks past the ceiling", "kim": "a total beside each call asked", "noa": "room given to each call asked"} {
		log.Reset()
		if code, out := post("/v1/me/agent-drafts/preview", agent, rules(true)); code != http.StatusConflict || out["error"] != "card_not_a_rule" || !strings.Contains(fmtAny(out["message"]), "a new one") {
			t.Errorf("%s: %d %v", why, code, out)
		}
		if said := log.String(); !strings.Contains(said, "agent draft: refused") || !strings.Contains(said, "reason=card_not_a_rule") || !strings.Contains(said, "status=409") || strings.Contains(said, agent+"-") {
			t.Errorf("%s, the log: %q", why, said)
		}
	}
	r.now = r.now.Add(2 * time.Hour)
	if code, out := post("/v1/me/agent-drafts/preview", "noa", rules(true)); code != http.StatusOK {
		t.Errorf("once that room is over: %d %v", code, out)
	}
	log.Reset()
	if code, _ := post("/v1/me/agent-drafts/preview", strings.Repeat("secret/", 40), rules(true)); code != http.StatusBadRequest || !strings.Contains(log.String(), "reason=unnamed") || strings.Contains(log.String(), "secret") {
		t.Errorf("a refusal in a sentence: %d, the log %q", code, log.String())
	}
	log.Reset()
	if code, _ := post("/v1/me/agent-drafts/preview", "rae", rules(false)); code != http.StatusOK || log.Len() != 0 {
		t.Errorf("one that isn't refused: %d, the log %q", code, log.String())
	}
}
