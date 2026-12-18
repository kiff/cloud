package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
)

// groupsOf is a draft's or preview's category lines as category → group
// (doors as "door:<id>"), and every line's words.
func groupsOf(t *testing.T, v map[string]any) (map[string]string, []string) {
	t.Helper()
	out := map[string]string{}
	var said []string
	lines, _ := v["category_lines"].([]any)
	for _, raw := range lines {
		l := raw.(map[string]any)
		k := l["category"].(string)
		if d, ok := l["door"].(string); ok {
			k = "door:" + d
		}
		out[k] = l["group"].(string)
		said = append(said, l["words"].(string))
	}
	return out, said
}

// KIFF draws the lines a draft's owner reads from what it enforces for the
// draft's Cards: kept with the draft, named by its version, served in the
// reader's words. Lines Coach still sends are never read or shown.
// Category: authority
// Attack: a draft carries lines that say less than its Cards let through (Coach's own), and the owner confirms them
func TestADraftsLinesAreKIFFsKeptAndVersioned(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}}))
	refund := card("rae-refund", "rae")
	refund["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	refund["on_exceed"] = "owner"
	coach := []map[string]any{{"group": "cant", "category": "money", "words": "Never refunds"}}
	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}, "lines": coach})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	groups, said := groupsOf(t, d)
	if groups["money"] != "asks_first" || groups["unclear"] != "cant" || groups["closed"] != "cant" {
		t.Errorf("KIFF's lines: %v", groups)
	}
	if strings.Contains(strings.Join(said, "|"), "Never refunds") || d["lines"] != nil {
		t.Errorf("Coach's lines reached the owner: %v", said)
	}
	stored, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
	if err != nil || len(stored.Lines) == 0 || strings.Contains(string(stored.Lines), "Never") {
		t.Fatalf("the lines kept: %v %s", err, stored.Lines)
	}
	if v := d["version"].(string); v != agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines) {
		t.Errorf("the version doesn't name the lines: %s", v)
	}
}

// When the tools' classes can't be read, KIFF draws no line rather than a
// guessed one; the draft is taken with its Cards' own lines.
func TestADraftsLinesAreNotGuessedWhenTheClassesCantBeRead(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(unreadableClasses{}))
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated || out["category_lines"] != nil {
		t.Fatalf("unreadable classes: %d %v", code, out["category_lines"])
	}
}

// Each category is in the group KIFF's decision makes true: a write a Card
// lets run goes ahead, held every call (a count of 0 a day on a Card that
// comes home) it asks; one category with one tool held and one running goes
// ahead; a search that runs goes ahead; money KIFF asks for asks.
// Category: authority
// Attack: a draft's lines draw a write its Cards let run as one the taf asks about first, and the owner confirms an ask that never comes
func TestADraftsLinesAreInTheGroupKIFFsDecisionMakesTrue(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}, "update_note": {Class: "write", Known: true, HandsOutRead: true},
		"browse_act_ab12": {Class: "write", Known: true, HandsOutRead: true}}))
	tenADay := map[string]any{"quantity": "count", "limit": 10, "window": "calendar_day"}
	note := func(id string, aggregates ...map[string]any) map[string]any {
		if len(aggregates) == 0 {
			aggregates = []map[string]any{tenADay}
		}
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "update_note"}}, "aggregates": aggregates}
	}
	held := note("rae-note", map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"})
	refusing := note("rae-note", map[string]any{"quantity": "count", "limit": 0, "window": "calendar_day"})
	refusing["on_exceed"] = "refuse"
	refund := card("rae-refund", "rae")
	refund["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	refund["on_exceed"] = "owner"
	refundRefusing := card("rae-refund", "rae")
	refundRefusing["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	act := map[string]any{"id": "rae-act", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "browse_act_ab12"}}, "aggregates": []map[string]any{tenADay}}
	for name, c := range map[string]struct {
		cards    []any
		category string
		want     string
	}{
		"a write that runs":          {[]any{note("rae-note")}, "change", "goes_ahead"},
		"a write held every call":    {[]any{held}, "change", "asks_first"},
		"a write refused every call": {[]any{refusing}, "change", "cant"},
		"one held and one running":   {[]any{held, note("rae-note2")}, "change", "goes_ahead"},
		"money KIFF asks for":        {[]any{refund}, "money", "asks_first"},
		// KIFF's ask is a breach a Card that doesn't come home refuses
		// (mandate's refuses): the call never reaches the owner.
		"money KIFF asks for on a Card that refuses": {[]any{refundRefusing}, "money", "cant"},
		"a search that runs":                         {[]any{act}, "search", "goes_ahead"},
		"no Card opens it: no line":                  {[]any{act}, "change", ""},
	} {
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": c.cards})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		if groups, _ := groupsOf(t, out); groups[c.category] != c.want {
			t.Errorf("%s: %s is %q, want %q (%v)", name, c.category, groups[c.category], c.want, groups)
		}
	}
}

// A grant whose tool KIFF finds no class for is gated as the gateway gates
// a tool no rule knows: closed where the Card doesn't open it, so its line
// is unclear under can't, never skipped.
func TestADraftsLinesCountAToolWithNoClassAsUnclear(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}}))
	mystery := map[string]any{"id": "rae-mystery", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "mystery_tool"}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{mystery}})
	if groups, _ := groupsOf(t, out); code != http.StatusCreated || groups["unclear"] != "cant" {
		t.Errorf("a tool with no class: %d %v", code, groups)
	}
}

// A tool whose calls hand out access opens data leaving, as gate_why says:
// closed where the Card doesn't open their class, so it can't. Where only
// some calls hand out, the others open the tool's own category, in the group
// gate_else makes true.
// Category: authority
// Attack: a draft's lines draw a tool that hands out access as a plain change, and the owner never reads that data leaves
func TestADraftsLinesDrawAHandOutAsDataLeaving(t *testing.T) {
	t.Parallel()
	every := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "write", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}}))
	some := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "write", Known: true, HandsOut: true, HandsOutRead: true}}))
	share := map[string]any{"id": "rae-share", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	_, out := every.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{share}})
	if groups, _ := groupsOf(t, out); groups["data_out"] != "cant" || groups["change"] != "" {
		t.Errorf("every call hands out: %v", groups)
	}
	_, out = some.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{share}})
	if groups, _ := groupsOf(t, out); groups["data_out"] != "cant" || groups["change"] != "goes_ahead" {
		t.Errorf("some calls hand out: %v", groups)
	}
	// An irreversible tool whose every call already asks, and that hands out
	// on some calls: gate_why is empty (the gates agree), and data leaving
	// is still drawn.
	asking := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true}}))
	held := map[string]any{"id": "rae-share", "subject": "rae", "domain": "gateway", "on_exceed": "owner",
		"grants":     []map[string]any{{"action": "update_note", "opens": []map[string]any{{"class": "irreversible"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}}
	_, out = asking.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{held}})
	if groups, _ := groupsOf(t, out); groups["data_out"] != "asks_first" || groups["change"] != "asks_first" {
		t.Errorf("an irreversible tool that asks and hands out on some calls: %v", groups)
	}
}

// A gated class KIFF lets run (gate open: an opened delete nothing counts;
// gate limits: within a count of every call) goes ahead.
func TestADraftsLinesOverAnOpenOrLimitsGateGoAhead(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"refund": {Class: "delete", Known: true, HandsOutRead: true}, "update_note": {Class: "delete", Known: true, HandsOutRead: true}}))
	opened := []map[string]any{{"class": "delete"}}
	for name, c := range map[string]map[string]any{
		"open": {"id": "rae-open", "subject": "rae", "domain": "gateway",
			"grants":     []map[string]any{{"action": "refund", "opens": opened}},
			"aggregates": []map[string]any{{"quantity": "sum(amount_cents)", "limit": 200000, "window": "calendar_day"}}},
		"limits": {"id": "rae-limits", "subject": "rae", "domain": "gateway",
			"grants":     []map[string]any{{"action": "update_note", "opens": opened}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}},
	} {
		_, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
		if groups, _ := groupsOf(t, out); groups["change"] != "goes_ahead" {
			t.Errorf("%s: %v", name, groups)
		}
	}
}

// The preview carries the lines the draft will, with a line per replying
// door, worded in the reader's language.
func TestThePreviewCarriesTheLinesAndTheDoors(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": {Class: "write", Known: true, HandsOutRead: true}}))
	body := map[string]any{"agent_id": "rae", "label": "Rae", "doors": []map[string]any{{"id": "email", "replies": "auto"}, {"id": "sms", "replies": "ask"}},
		"cards": []any{map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
	var got map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	groups, said := groupsOf(t, got)
	if rr.Code != http.StatusOK || groups["change"] != "goes_ahead" || groups["door:email"] != "goes_ahead" || groups["door:sms"] != "asks_first" ||
		!strings.Contains(strings.Join(said, "|"), "Replying on email: goes ahead") {
		t.Fatalf("preview: %d %v %q", rr.Code, groups, said)
	}
	code, d := r.submit(admin(), body)
	if dg, _ := groupsOf(t, d); code != http.StatusCreated || dg["door:sms"] != "asks_first" {
		t.Errorf("the draft's doors: %d %v", code, dg)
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
