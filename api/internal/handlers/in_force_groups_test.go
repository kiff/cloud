package handlers

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: what an agent may do reads the same on its approval and on its Cards once they're in force, and from what's enforced now
// Category: truth
// Attack: the approval says that a call asks, and the page that's read afterwards says that it goes ahead, or leaves it out; or a tool
// that asks since its app changed it goes on standing where it was
// Refused: both are drawn by one code: the same words in the same groups; a tool's new class moves its line at the next read
func TestCardsInForceReadAsTheirApprovalDid(t *testing.T) {
	tools := classedTools{
		"refund_charge": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true, Amount: "amount", AmountUnit: "EUR"},
		"read_charge":   tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message":  tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
	}
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(tools))
	pays := map[string]any{"id": "rae-refund", "subject": "rae", "domain": "gateway",
		"grants":     []map[string]any{{"action": "refund_charge", "per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 15000}}}},
		"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": 200000, "window": "calendar_day"}}}
	looks := map[string]any{"id": "rae-looks", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "read_charge"}, {"action": "post_message"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{pays, looks}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	read := func(path string) map[string]any {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodGet, path, nil)
		var out map[string]any
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body.String())
		}
		return out
	}
	id := d["id"].(string)
	approval := read("/v1/me/agent-drafts/" + id)
	if got := read("/v1/me/agents/rae/card-lines"); got["cards"] != float64(0) || got["category_lines"] != nil {
		t.Fatalf("before the yes it may do nothing: %v", got)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": approval["version"]}); rr.Code != http.StatusOK {
		t.Fatalf("the yes: %d %s", rr.Code, rr.Body.String())
	}
	tab := read("/v1/me/agents/rae/card-lines")
	// Each line says its heading, and what its calls do is said beside it on the approval alone.
	kinds := 0
	for _, l := range jsonObjects(approval["category_lines"]) {
		if want := wordsIn(langEN).GroupHeading(jsonStr(l["group"])); want == "" || l[groupWordsKey] != want {
			t.Errorf("under %q: %v", l[groupWordsKey], l)
		}
		if l[categoryWordsKey] != nil {
			kinds++
		}
	}
	if kinds < 3 {
		t.Errorf("%d lines of the approval say what their calls do: %v", kinds, approval["category_lines"])
	}
	for _, l := range jsonObjects(tab["category_lines"]) {
		if l[categoryWordsKey] != nil {
			t.Errorf("said again on the Card in force: %v", l)
		}
	}
	// The order of two Cards' limits within a group is the only thing that may differ.
	if was, is := byGroup(approval["category_lines"]), byGroup(tab["category_lines"]); !reflect.DeepEqual(was, is) {
		t.Fatalf("the approval said\n%v\nand the Cards in force say\n%v", was, is)
	}
	if lines, _ := tab["category_lines"].([]any); len(lines) < 4 {
		t.Fatalf("too few lines to hold anything: %v", tab)
	}
	// What's left of each limit comes with it where it's asked for: the same as the Cards' own list says, each with its Card.
	if tab[asksNoneKey] != nil || tab[onlyReadsKey] != nil {
		t.Errorf("a refund past its figure asks: %v, %v", tab[asksNoneKey], tab[onlyReadsKey])
	}
	if tab["limits"] != nil {
		t.Errorf("limits nobody asked for: %v", tab["limits"])
	}
	left := map[string][]string{}
	for _, l := range jsonObjects(read("/v1/me/agents/rae/card-lines?include=use")["limits"]) {
		id := jsonStr(l["card"])
		delete(l, "card")
		if want := map[string]string{"rae-refund": "€2,000 of €2,000 left today", "rae-looks": "50 of 50 left today"}[id]; l[leftWordsKey] != want {
			t.Errorf("%s has %v left, want %q", id, l[leftWordsKey], want)
		}
		// Of what, in the very words that the lines have for it.
		if of := jsonStr(l[ofWordsKey]); of == "" || !slices.ContainsFunc(jsonObjects(tab["category_lines"]), func(o map[string]any) bool { return o["words"] == of }) {
			t.Errorf("%s says it's of %q, and the lines say %v", id, of, tab["category_lines"])
		}
		delete(l, ofWordsKey)
		delete(l, leftWordsKey) // these two are this read's alone
		b, _ := json.Marshal(l)
		left[id] = append(left[id], string(b))
	}
	own := map[string][]string{}
	for _, m := range jsonObjects(read("/v1/me/mandates?include=use")["mandates"]) {
		for _, l := range jsonObjects(m["limits"]) {
			b, _ := json.Marshal(l)
			own[jsonStr(m["id"])] = append(own[jsonStr(m["id"])], string(b))
		}
	}
	if len(left) != 2 || !reflect.DeepEqual(left, own) {
		t.Errorf("what's left reads\n%v\nand on the Cards' own list\n%v", left, own)
	}
	tools["post_message"] = tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true}
	if after := read("/v1/me/agents/rae/card-lines"); reflect.DeepEqual(after, tab) {
		t.Errorf("a tool that KIFF decides otherwise since still reads as it did: %v", after)
	}
}

// byGroup is each group's lines, whole, in one order.
func byGroup(lines any) map[string][]string {
	out := map[string][]string{}
	for _, l := range jsonObjects(lines) {
		delete(l, categoryWordsKey) // an approval's alone (withHeadings)
		b, _ := json.Marshal(l)
		g, _ := l["group"].(string)
		out[g] = append(out[g], string(b))
		slices.Sort(out[g])
	}
	return out
}

// Invariant: the kind a tool is headed by is the one of KIFF's line about it, and never the class that its calls are held to
// Category: truth
// Attack: a taf that only opens a page reads "changes" over it, on a Card that says it can't change anything; or a drafter writes the
// heading itself
// Refused: opening a page is a read there, though it's held as a change; what a draft brings as its own is taken off
func TestAToolIsHeadedByWhatItDoesOnItsCard(t *testing.T) {
	lines, err := cardlines.Draw([]cardlines.Tool{
		{Category: cardlines.CategoryOf("browse_open_ab12", mandate.ClassWrite, false, false, false), Action: "browse_open_ab12"},
		{Category: cardlines.DataOut, Action: "add_event", Shut: true},
		{Category: cardlines.CategoryOf("add_event", mandate.ClassWrite, false, false, false), Action: "add_event"},
		{Category: cardlines.DataOut, Action: "pay_out", Held: true},
		{Category: cardlines.CategoryOf("pay_out", mandate.ClassMoney, false, false, false), Action: "pay_out", Held: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	grant := func(action string) map[string]any {
		return map[string]any{"action": action, "tool_class": mandate.ClassWrite, "does": "read"}
	}
	c := map[string]any{"grants": []any{grant("browse_open_ab12"), grant("Add_Event"), grant("pay_out"), grant("elsewhere")}}
	withDoes([]map[string]any{c}, lines)
	for i, want := range []any{"read", "change", "money", nil} {
		g := jsonObjects(c["grants"])[i]
		if g["does"] != want || g["tool_class"] != mandate.ClassWrite {
			t.Errorf("%v: does %v, want %v; held as %v", g["action"], g["does"], want, g["tool_class"])
		}
	}
}
