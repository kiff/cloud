package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The Card as lines by category: a draft
// may carry the lines its owner reads. They're kept and served with it, its
// version names them, so a draft confirmed was the one read, and a draft
// whose lines say less than its Cards let through is refused by id, failing
// closed. A draft with none is drawn from its Cards as before.
// Category: authority
// Attack: a draft's lines understate what its Cards let through, and the owner confirms that
func TestADraftsLinesAreKeptVersionedAndNeverUnderstateItsCards(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}}))
	lines := []map[string]any{
		{"group": "goes_ahead", "category": "money", "words": "Refunds a payment, up to €150 each"},
		{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"},
	}
	refund := card("rae-refund", "rae")
	refund["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}

	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}, "lines": lines})
	if code != http.StatusCreated {
		t.Fatalf("submit with lines: %d %v", code, d)
	}
	got, _ := json.Marshal(d["lines"])
	if !strings.Contains(string(got), `"category":"money"`) || !strings.Contains(string(got), "Refunds a payment, up to €150 each") {
		t.Fatalf("the draft's view doesn't carry its lines: %s", got)
	}
	stored, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
	if err != nil || len(stored.Lines) == 0 {
		t.Fatalf("the lines weren't kept: %v %s", err, stored.Lines)
	}
	cards, _ := json.Marshal([]any{refund})
	if v := d["version"].(string); v == agentdrafts.VersionOf("rae", "Rae", stored.Cards) || v != agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines) {
		t.Errorf("the version doesn't name the lines: %s (cards %s)", v, cards)
	}

	// Money drawn as something the taf can't do, or left out, is refused: the owner would confirm less than the Card lets through.
	for _, under := range [][]map[string]any{
		{{"group": "cant", "category": "money", "words": "Never refunds"}, lines[1]},
		{lines[1]},
	} {
		if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}, "lines": under}); code != http.StatusUnprocessableEntity ||
			!strings.Contains(out["error"].(string), "lines_understate") {
			t.Errorf("understated lines: %d %v", code, out)
		}
	}
	// Lines it can't read are refused before anything is kept.
	if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund},
		"lines": []map[string]any{{"group": "maybe", "category": "money", "words": "x"}}}); code != http.StatusBadRequest {
		t.Errorf("unreadable lines: %d %v", code, out)
	}
	// No lines: the version it always had, and no lines in its view.
	code, plain := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}})
	if code != http.StatusCreated || plain["lines"] != nil {
		t.Fatalf("a draft with no lines: %d %v", code, plain)
	}
	if p, _ := r.drafts.Get(t.Context(), "t1", plain["id"].(string)); plain["version"] != agentdrafts.VersionOf("rae", "Rae", p.Cards) {
		t.Errorf("a draft with no lines changed its version: %v", plain["version"])
	}
}

// The lines are checked against the tools' classes KIFF enforces: when those
// can't be read, a draft with lines is refused, never taken unchecked.
func TestADraftsLinesAreRefusedWhenTheClassesCantBeRead(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(unreadableClasses{}))
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")},
		"lines": []map[string]any{{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}}})
	if code != http.StatusServiceUnavailable {
		t.Fatalf("lines with unreadable classes: %d %v", code, out)
	}
	_ = tooloutcome.ToolClass{}
}

// A line under "asks you first" promises an ask: KIFF takes it only where
// its Cards hold every call of that category (gate asks or closed, or a
// count of 0 a day), never for a category its Cards let run. Search,
// identity and data leaving aren't decided by a Card's gate (tafs cloud
// draws them under asks first while their enforcement isn't live), so those
// keep any group but can't.
// Category: authority
// Attack: a draft draws a write its Cards let run as one the taf asks about first, and the owner confirms an ask that never comes
func TestADraftsAsksFirstLineNeedsACardThatHolds(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}, "update_note": {Class: "write", Known: true, HandsOutRead: true},
		"browse_act_ab12": {Class: "write", Known: true, HandsOutRead: true}}))
	tenADay := map[string]any{"quantity": "count", "limit": 10, "window": "calendar_day"}
	unclear := map[string]any{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}
	note := func(aggregates ...map[string]any) map[string]any {
		if len(aggregates) == 0 {
			aggregates = []map[string]any{tenADay}
		}
		return map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}}, "aggregates": aggregates}
	}
	line := func(group, category string) map[string]any {
		return map[string]any{"group": group, "category": category, "words": "A line the owner reads"}
	}
	submit := func(cards []any, lines ...map[string]any) (int, map[string]any) {
		return r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": cards, "lines": append(lines, unclear)})
	}

	// A write the Card lets run: asks first understates it, goes ahead doesn't.
	if code, out := submit([]any{note()}, line("asks_first", "change")); code != http.StatusUnprocessableEntity || !strings.Contains(out["error"].(string), "lines_understate") {
		t.Errorf("asks first for a write that runs: %d %v", code, out)
	}
	if code, out := submit([]any{note()}, line("hands_to_you", "change")); code != http.StatusUnprocessableEntity {
		t.Errorf("hands to you for a write that runs: %d %v", code, out)
	}
	if code, out := submit([]any{note()}, line("goes_ahead", "change")); code != http.StatusCreated {
		t.Errorf("goes ahead for a write that runs: %d %v", code, out)
	}
	// The same write held every call (a count of 0 a day): asks first is what KIFF does.
	held := note(map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"})
	if code, out := submit([]any{held}, line("asks_first", "change")); code != http.StatusCreated {
		t.Errorf("asks first for a write held every call: %d %v", code, out)
	}
	// Money always asks its owner.
	refund := card("rae-refund", "rae")
	refund["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	if code, out := submit([]any{refund}, line("asks_first", "money")); code != http.StatusCreated {
		t.Errorf("asks first for money: %d %v", code, out)
	}
	// One category, two tools, one held and one not: its one line speaks for both, so it can't say asks first.
	if code, out := submit([]any{held, map[string]any{"id": "rae-note2", "subject": "rae", "domain": "gateway",
		"grants": []map[string]any{{"action": "update_note"}}, "aggregates": []map[string]any{tenADay}}}, line("asks_first", "change")); code != http.StatusUnprocessableEntity {
		t.Errorf("asks first for a category one Card holds and another lets run: %d %v", code, out)
	}
	// Search is no exception: where the Cards let browse_act run, its line goes ahead.
	act := map[string]any{"id": "rae-act", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "browse_act_ab12"}}, "aggregates": []map[string]any{tenADay}}
	if code, out := submit([]any{act}, line("asks_first", "search")); code != http.StatusUnprocessableEntity {
		t.Errorf("asks first for a search that runs: %d %v", code, out)
	}
	if code, out := submit([]any{act}, line("goes_ahead", "search")); code != http.StatusCreated {
		t.Errorf("goes ahead for a search that runs: %d %v", code, out)
	}
}

// A grant whose tool KIFF finds no class for is a category KIFF can't name:
// it counts as unclear, so the lines must say so, never skip it.
// Category: authority
// Attack: a draft grants a tool KIFF has no class for, and the lines leave it out
func TestADraftsLinesCountAToolWithNoClassAsUnclear(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}}))
	mystery := map[string]any{"id": "rae-mystery", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "mystery_tool"}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{mystery},
		"lines": []map[string]any{{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmtAny(out["error"]), "unclear") {
		t.Errorf("a tool with no class, unclear under can't: %d %v", code, out)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{mystery},
		"lines": []map[string]any{{"group": "asks_first", "category": "unclear", "words": "Anything it can't read clearly, it asks you first"}}})
	if code != http.StatusCreated {
		t.Errorf("a tool with no class, unclear under asks first: %d %v", code, out)
	}
}

// A tool whose calls hand out access (a share link, an invite) opens data
// leaving, as tafs cloud reads it from gate_why, whatever the tool's class:
// KIFF asks its owner for those calls, and the lines say so under data_out.
// Category: authority
// Attack: a draft's lines draw a tool that hands out access as a plain change, and the two sides refuse each other or the owner never reads that data leaves
func TestADraftsLinesDrawAHandOutAsDataLeaving(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "write", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}}))
	share := map[string]any{"id": "rae-share", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	unclear := map[string]any{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{share},
		"lines": []map[string]any{{"group": "goes_ahead", "category": "change", "words": "Changes a note"}, unclear}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmtAny(out["error"]), "data_out") {
		t.Errorf("a hand-out drawn as a change: %d %v", code, out)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{share},
		"lines": []map[string]any{{"group": "asks_first", "category": "data_out", "words": "Sharing a note asks you first"}, unclear}})
	if code != http.StatusCreated {
		t.Errorf("a hand-out drawn as data leaving, asks first: %d %v", code, out)
	}
}

// A gated class KIFF lets run (gate open: an opened delete nothing counts;
// gate limits: within a count of every call) is never drawn as asking first.
// Category: authority
// Attack: a draft draws a delete the Card opens, or one within its count, as one the taf asks about first
func TestADraftsAsksFirstLineOverAnOpenOrLimitsGate(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"refund": {Class: "delete", Known: true, HandsOutRead: true}, "update_note": {Class: "delete", Known: true, HandsOutRead: true}}))
	unclear := map[string]any{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}
	opened := []map[string]any{{"class": "delete"}}
	for name, c := range map[string]map[string]any{
		"open": {"id": "rae-open", "subject": "rae", "domain": "gateway",
			"grants":     []map[string]any{{"action": "refund", "opens": opened}},
			"aggregates": []map[string]any{{"quantity": "sum(amount_cents)", "limit": 200000, "window": "calendar_day"}}},
		"limits": {"id": "rae-limits", "subject": "rae", "domain": "gateway",
			"grants":     []map[string]any{{"action": "update_note", "opens": opened}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}},
	} {
		shown, _ := json.Marshal(c)
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c},
			"lines": []map[string]any{{"group": "asks_first", "category": "change", "words": "Deletes; asks you first"}, unclear}})
		if code != http.StatusUnprocessableEntity || !strings.Contains(fmtAny(out["error"]), "change") {
			t.Errorf("%s: asks first over a gate that runs: %d %v (%s)", name, code, out, shown)
		}
		code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c},
			"lines": []map[string]any{{"group": "goes_ahead", "category": "change", "words": "Deletes"}, unclear}})
		if code != http.StatusCreated {
			t.Errorf("%s: goes ahead over a gate that runs: %d %v", name, code, out)
		}
	}
}

// A tool that hands out access on some calls only opens two categories:
// data leaving for those calls (KIFF asks each), and its class's for the
// others, held by what KIFF does with them (gate_else).
// Category: authority
// Attack: a tool's calls that hand out nothing run unasked while the lines name only the hand-out
func TestADraftsLinesDrawASometimesHandOutTwice(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "write", Known: true, HandsOut: true, HandsOutRead: true}}))
	c := map[string]any{"id": "rae-share", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	unclear := map[string]any{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}
	data := map[string]any{"group": "asks_first", "category": "data_out", "words": "Sharing a note asks you first"}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}, "lines": []map[string]any{data, unclear}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmtAny(out["error"]), "change") {
		t.Errorf("only the hand-out drawn: %d %v", code, out)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c},
		"lines": []map[string]any{data, {"group": "asks_first", "category": "change", "words": "Changes a note; asks you first"}, unclear}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmtAny(out["error"]), "change") {
		t.Errorf("the other calls drawn as asking: %d %v", code, out)
	}
	code, out = r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c},
		"lines": []map[string]any{data, {"group": "goes_ahead", "category": "change", "words": "Changes a note"}, unclear}})
	if code != http.StatusCreated {
		t.Errorf("both drawn as KIFF does them: %d %v", code, out)
	}
}

func fmtAny(v any) string { s, _ := v.(string); return s }

// linesYAML is the refund domain with a write, a browser act and a tool no
// class is stored for.
var linesYAML = strings.Replace(strings.Replace(refundCentsYAML, "permissions:\n", `  - name: update_note
    allowed_states: [requested]
    required_permissions: [tools.update_note]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: browse_act_ab12
    allowed_states: [requested]
    required_permissions: [tools.browse_act_ab12]
    risk: low
    approval: never
    executor: cloud.proxy
  - name: mystery_tool
    allowed_states: [requested]
    required_permissions: [tools.mystery_tool]
    risk: low
    approval: never
    executor: cloud.proxy
permissions:
`, 1), "[tools.refund]\n`", "[tools.refund, tools.update_note, tools.browse_act_ab12, tools.mystery_tool]\n`", 1)
