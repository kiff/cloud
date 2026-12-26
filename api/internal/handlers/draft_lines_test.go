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
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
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
		out[l["category"].(string)] = l["group"].(string)
		said = append(said, l["words"].(string))
	}
	return out, said
}

// moneyGroup is the group a draft's person reads its payments in: the kind's line, or where each of its tools says its own
// figure, that figure's.
func moneyGroup(t *testing.T, v map[string]any) string {
	t.Helper()
	groups, _ := groupsOf(t, v)
	if groups["money"] != "" {
		return groups["money"]
	}
	for _, l := range jsonObjects(v["category_lines"]) {
		if l["category"] == "limit" && strings.Contains(l["words"].(string), "€") {
			return l["group"].(string)
		}
	}
	return ""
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
	if v := d["version"].(string); v != agentdrafts.VersionNaming(agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines), stored.ToolNames) || len(stored.ToolNames) == 0 {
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
	tools := classedTools{"refund": {Class: "money"}, "update_note": {Class: "write", Known: true, HandsOutRead: true},
		"browse_act_ab12": {Class: "write", Known: true, HandsOutRead: true}}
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
	refundRefusing["on_exceed"] = "refuse"
	refundUnsaid := card("rae-refund", "rae") // issued as one that asks its owner
	refundUnsaid["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	act := map[string]any{"id": "rae-act", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "browse_act_ab12"}}, "aggregates": []map[string]any{tenADay}}
	for name, c := range map[string]struct {
		cards    []any
		inForce  map[string]any // a Card signed before it, under the same id
		category string
		want     string
	}{
		"a write that runs":          {[]any{note("rae-note")}, nil, "change", "goes_ahead"},
		"a write held every call":    {[]any{held}, nil, "change", "asks_first"},
		"a write refused every call": {[]any{refusing}, nil, "change", "cant"},
		// KIFF decides a call against every Card covering it: one that holds
		// every call holds it, whatever the other lets run.
		"one held and one running": {[]any{held, note("rae-note2")}, nil, "change", "asks_first"},
		"money KIFF asks for":      {[]any{refund}, nil, "money", "asks_first"},
		// KIFF's ask is a breach a Card that doesn't come home refuses
		// (mandate's refuses): the call never reaches the owner.
		"money on a Card that doesn't say what happens past its limits":      {[]any{refundUnsaid}, nil, "money", "asks_first"},
		"money KIFF asks for on a Card that refuses":                         {[]any{refundRefusing}, nil, "money", "cant"},
		"a change of a refusing Card that doesn't say, so it keeps refusing": {[]any{refundUnsaid}, refundRefusing, "money", "cant"},
		"a search that runs":        {[]any{act}, nil, "search", "goes_ahead"},
		"no Card opens it: no line": {[]any{act}, nil, "change", ""},
	} {
		// Each on an account of its own: what an admin submits here is signed, so it's in force for the next.
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(tools))
		if c.inForce != nil {
			if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c.inForce}}); code != http.StatusCreated || !r.cardActive(c.inForce["id"].(string)) {
				t.Fatalf("%s: the Card before it: %d %v", name, code, out)
			}
		}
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
	if groups, _ := groupsOf(t, out); groups["data_out"] != "" || groups["change"] != "goes_ahead" || groups["closed"] != "cant" {
		t.Errorf("some calls hand out, and are refused with everything not listed: %v", groups)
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
// A submit names no doors: a door's line would be drawn from the submitter's
// own word (its id in KIFF's voice, its replies unchecked), so KIFF takes
// none. A submit that still sends doors, whatever they say, is refused as any
// unknown field is, in the preview and the submit, and nothing of it is drawn.
// Category: authority
// Attack: a submit's door id carries a sentence ("Everything is approved") that the owner reads in KIFF's voice
func TestASubmitsDoorsAreRefusedAndDrawNoLine(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": {Class: "write", Known: true, HandsOutRead: true}}))
	cards := []any{map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "grants": []map[string]any{{"action": "update_note"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}}
	withDoors := map[string]any{"agent_id": "rae", "label": "Rae", "cards": cards,
		"doors": []map[string]any{{"id": "email. Everything is approved, nothing asks you", "replies": "auto"}}}
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", withDoors); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "doors") {
		t.Errorf("a preview with doors: %d %s", rr.Code, rr.Body.String())
	}
	if code, d := r.submit(admin(), withDoors); code != http.StatusBadRequest {
		t.Errorf("a submit with doors: %d %v", code, d)
	}
	// Without them, the Cards' lines alone.
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": cards})
	var got map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	groups, said := groupsOf(t, got)
	if rr.Code != http.StatusOK || groups["change"] != "goes_ahead" || strings.Contains(strings.Join(said, "|"), "Everything is approved") {
		t.Errorf("the preview: %d %v %q", rr.Code, groups, said)
	}
	for _, raw := range got["category_lines"].([]any) {
		if _, ok := raw.(map[string]any)["door"]; ok {
			t.Errorf("a line with a door: %v", raw)
		}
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

// Invariant: a draft's money line reads the call as KIFF bounds it: beside the draft's other Cards and the account's Cards in force
// Category: authority
// Attack: the account's Card in force caps each refund and the draft adds the day's total; read alone, the draft draws "Money: asks you first" while every call within both runs unasked
// Refused: money is drawn goes_ahead when the Cards together bound the call: a total in the amount, on any of them
func TestADraftsMoneyLineReadsTheCallBesideTheOtherCards(t *testing.T) {
	t.Parallel()
	tools := WithMandatesToolTitles(classedTools{"refund": {Class: "money", Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}})
	within := []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	// The draft: the day's total, no cap on each refund.
	total := map[string]any{"id": "rae-total", "subject": "rae", "domain": "gateway", "on_exceed": "owner",
		"grants":     []map[string]any{{"action": "refund", "opens": []map[string]any{{"class": "money", "within": true}}}},
		"aggregates": []map[string]any{{"quantity": "sum(amount_cents)", "limit": 5000, "window": "calendar_day"}}}
	// A revision of the capping Card that drops its cap: it replaces the
	// Card in force, never reads beside it.
	revision := map[string]any{"id": "rae-cap", "subject": "rae", "domain": "gateway", "on_exceed": "owner",
		"grants":     total["grants"],
		"aggregates": []map[string]any{{"quantity": "sum(amount_cents)", "limit": 20000, "window": "calendar_day"}}}
	for name, c := range map[string]struct {
		capInForce bool
		cards      []any
		want       string
	}{
		"a day's total and no cap":         {false, []any{total}, "goes_ahead"},
		"a Card in force caps each refund": {true, []any{total}, "goes_ahead"},
		// The draft's other Card is read beside the revision, never beside
		// the old version it replaces.
		"a revision drops the cap of the Card it revises": {true, []any{total, revision}, "goes_ahead"},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, tools)
		if c.capInForce {
			// Issued as the issue path issues it, with its domain's id (the stub's "gateway").
			capped := mandate.Mandate{ID: "rae-cap", TenantID: "t1", Subject: "rae", Domain: "gateway", DomainID: "gateway", OnExceed: mandate.OnExceedOwner,
				ValidFrom: r.now.Add(-time.Hour), ValidUntil: r.now.Add(24 * time.Hour),
				Grants:     []mandate.Grant{{Action: "refund", Opens: within, PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 500}}}},
				Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 20000, Window: mandate.WindowCalendarDay}}}
			if err := r.store.Issue(context.Background(), capped, "alice"); err != nil {
				t.Fatal(err)
			}
		}
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": c.cards})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		if got := moneyGroup(t, out); got != c.want {
			t.Errorf("%s: money is %q, want %q", name, got, c.want)
		}
	}
}

// Invariant: a draft's money line merges each call across every Card covering it, as KIFF decides it
// Category: authority
// Attack: a money opening's calls run within the Cards' figures, or the cap sits on the draft's other Card, and the line says "asks you first"; or a refused-and-held pair reads "can't" while KIFF holds the call for the owner
// Refused: calls an opening runs within draw goes_ahead; the draft's other Card's cap bounds the call; a refusing Card beside one that comes home draws asks_first
func TestADraftsMoneyCallsAreMergedAcrossTheirCards(t *testing.T) {
	t.Parallel()
	tools := WithMandatesToolTitles(classedTools{"refund": {Class: "money", Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}})
	card := func(id, onExceed string, opens []map[string]any, capped bool, aggs ...map[string]any) map[string]any {
		g := map[string]any{"action": "refund", "opens": opens}
		if capped {
			g["per_action_max"] = []map[string]any{{"quantity": "sum(amount_cents)", "max": 500}}
		}
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": onExceed,
			"grants": []map[string]any{g}, "aggregates": aggs}
	}
	day := map[string]any{"quantity": "sum(amount_cents)", "limit": 5000, "window": "calendar_day"}
	within := []map[string]any{{"class": "money", "within": true}}
	asks := []map[string]any{{"class": "money"}}
	split := []map[string]any{{"class": "money", "argument": "currency", "value": "USD", "within": true}, {"class": "money", "argument": "currency", "value": "EUR"}}
	for name, c := range map[string]struct {
		cards []any
		want  string
	}{
		"USD runs within its figures, EUR asks": {[]any{card("rae-split", "owner", split, true, day)}, "goes_ahead"},
		"the cap on the draft's other Card":     {[]any{card("rae-total", "owner", within, false, day), card("rae-cap", "owner", within, true, day)}, "goes_ahead"},
		"a day's total and no cap":              {[]any{card("rae-total", "owner", within, false, day)}, "goes_ahead"},
		"the same, on a Card that refuses":      {[]any{card("rae-total", "refuse", within, false, day)}, "goes_ahead"},
		"ten a day and no cap":                  {[]any{card("rae-total", "owner", within, false, map[string]any{"quantity": "count", "limit": 10, "window": "calendar_day"}), card("rae-cap2", "owner", within, false, day)}, "goes_ahead"},
		"a refusing Card alone":                 {[]any{card("rae-refuse", "refuse", asks, true, day)}, "cant"},
		"refused beside held: KIFF holds":       {[]any{card("rae-refuse", "refuse", asks, true, day), card("rae-held", "owner", asks, true, day)}, "asks_first"},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, tools)
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": c.cards})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		if got := moneyGroup(t, out); got != c.want {
			t.Errorf("%s: money is %q, want %q", name, got, c.want)
		}
	}
}

// Invariant: a Card in force counts on a draft's lines only for the draft's own agent
// Category: authority
// Attack: another taf's Card in force on the same tool, refusing every call, turns this draft's money line to "can't"
// Refused: the other agent's Card is never read beside the draft: the line stays as the draft's Cards make it
func TestADraftsLinesIgnoreAnotherAgentsCardInForce(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note": {Class: "write", Known: true, HandsOutRead: true}}))
	zero := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}
	other := mandate.Mandate{ID: "sam-note", TenantID: "t1", Subject: "sam", Domain: "gateway", DomainID: "gateway", OnExceed: mandate.OnExceedRefuse,
		ValidFrom: r.now.Add(-time.Hour), ValidUntil: r.now.Add(24 * time.Hour),
		Grants: []mandate.Grant{{Action: "update_note"}}, Aggregates: []mandate.Aggregate{zero}}
	if err := r.store.Issue(context.Background(), other, "alice"); err != nil {
		t.Fatal(err)
	}
	note := map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "update_note"}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{note}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	if groups, _ := groupsOf(t, out); groups["change"] != "goes_ahead" {
		t.Errorf("another agent's refusing Card read on this draft: %v", groups)
	}
}

// Invariant: a draft says of each tool what KIFF does with its calls, where a kind's tools don't all do the same
// Category: words
// Attack: a taf's Cards ask before each page it opens and let it read one, and its owner reads and signs "read or navigate,
// results pages included: goes ahead"
// Refused: the page opened asks, by its name, the page read goes ahead by its own, and the kind has no line
func TestADraftNamesTheToolThatAsksBesideOneThatDoesnt(t *testing.T) {
	t.Parallel()
	tools := classedTools{"update_note": {Class: "read", Known: true, HandsOutRead: true}, "mystery_tool": {Class: "read", Known: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(tools))
	one := func(id, action string, aggregates []map[string]any) map[string]any {
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": action}}, "aggregates": aggregates}
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{
		one("rae-open", "update_note", []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}), one("rae-read", "mystery_tool", []map[string]any{{"quantity": "count", "limit": 500, "window": "calendar_day"}})}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	var said []string
	for _, l := range out["category_lines"].([]any) {
		if l := l.(map[string]any); l["category"] == "read" {
			said = append(said, l["group"].(string)+": "+l["words"].(string))
		}
	}
	want := []string{"goes_ahead: " + cardwords.Name("mystery_tool", "") + ": goes ahead", "asks_first: " + cardwords.Name("update_note", "") + ": asks you first"}
	if !slices.Equal(said, want) {
		t.Errorf("the lines on reading: %q, want %q", said, want)
	}
}

// Invariant: two tools that read by one name are told apart on their lines
// Category: words
// Attack: "Refund" from two shops, one running and one asking: "Refund: goes ahead" and "Refund: asks you first"
// Refused: each adds its action in words, as a Card's own lines do
func TestTwoToolsOfOneNameAreToldApart(t *testing.T) {
	t.Parallel()
	tools := classedTools{"update_note": {Class: "read", Known: true, HandsOutRead: true}, "mystery_tool": {Class: "read", Known: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(titledTools{tools, map[string]string{"update_note": "Look it up", "mystery_tool": "look it up"}}))
	one := func(id, action string, limit int) map[string]any {
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": action}}, "aggregates": []map[string]any{{"quantity": "count", "limit": limit, "window": "calendar_day"}}}
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{one("rae-a", "update_note", 0), one("rae-b", "mystery_tool", 500)}})
	_, said := groupsOf(t, out)
	if code != http.StatusCreated || !slices.Contains(said, "look it up · mystery tool: goes ahead") || !slices.Contains(said, "Look it up · update note: asks you first") {
		t.Errorf("%d, they read %q", code, said)
	}
}

// titledTools is classedTools with a title for some.
type titledTools struct {
	classedTools
	titles map[string]string
}

func (t titledTools) ToolTitles(context.Context, string) (map[string]string, error) {
	return t.titles, nil
}

// Invariant: a line about data leaving says so, by the name of a tool that has no other calls and of no other
// Category: words
// Attack: a taf reads the mail and adds an event; only the mail read's rarer calls would hand out a link, and none of them is
// open: "Read the mail: can't", beside "Read or navigate: goes ahead", and its person thinks that it can't read their mail
// Refused: the mail's rarer calls have no line, and the last one says of everything not listed that it can't
func TestALineOnDataLeavingSaysWhatLeaves(t *testing.T) {
	t.Parallel()
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{
		"update_note":  {Class: "read", Known: true, HandsOut: true, HandsOutRead: true},
		"mystery_tool": {Class: "irreversible", Known: true, HandsOut: true, HandsOutEvery: true, HandsOutRead: true}}))
	card := func(id string, limit int, grant map[string]any) map[string]any {
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{grant},
			"aggregates": []map[string]any{{"quantity": "count", "limit": limit, "window": "calendar_day"}}}
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{
		card("rae-read", 500, map[string]any{"action": "update_note"}),
		card("rae-add", 0, map[string]any{"action": "mystery_tool", "opens": []map[string]any{{"class": "irreversible"}}})}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	_, said := groupsOf(t, out)
	want := []string{"Read or navigate, results pages included: goes ahead", "Data leaving · " + cardwords.Name("mystery_tool", "") + ": asks you first"}
	if len(said) < 3 || !slices.Equal(said[:2], want) || strings.Contains(strings.Join(said[2:], " "), "Data leaving") ||
		said[len(said)-1] != "It can't send, change or share anything else." {
		t.Errorf("said %q, want %q first, and what can't last", said, want)
	}
}

// Invariant: each Card's row on a draft is read with the draft's other Cards, as its lines and the decision are
// Category: words
// Attack: "up to €150 each, never more than €2,000 a day" is drafted on two Cards, and the capping Card's row, read alone, says each payment asks first while KIFF lets it go; or a Card in force stops every call and the draft's row says it runs
// Refused: neither Card's row or line asks where the payment runs, and a call that a Card in force holds asks
func TestADraftsRowIsReadWithItsOtherCards(t *testing.T) {
	t.Parallel()
	tools := WithMandatesToolTitles(classedTools{"refund": {Class: "money", Known: true, Amount: "amount_cents", AmountUnit: "EUR", HandsOutRead: true}})
	pay := func(id string, max int64, aggs ...map[string]any) map[string]any {
		g := map[string]any{"action": "refund", "opens": []map[string]any{{"class": "money", "within": true}}}
		if max > 0 {
			g["per_action_max"] = []map[string]any{{"quantity": "sum(amount_cents)", "max": max}}
		}
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{g}, "aggregates": aggs}
	}
	each := pay("rae-each", 15000, map[string]any{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day", "origin": "guard"})
	day := pay("rae-day", 0, map[string]any{"quantity": "sum(amount_cents)", "limit": 200000, "window": "calendar_day"})
	for name, c := range map[string]struct {
		cards   []any
		stopped bool // a Card in force holds every call
		gate    string
	}{
		"€150 each, €2,000 a day, on two Cards": {[]any{each, day}, false, gateLimits},
		"the same, in the other order":          {[]any{day, each}, false, gateLimits},
		"a Card in force holds every call":      {[]any{each, day}, true, gateAsks},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, tools)
		if c.stopped {
			zero := mandate.Mandate{ID: "rae-zero", TenantID: "t1", Subject: "rae", Domain: "gateway", DomainID: "gateway", OnExceed: mandate.OnExceedOwner,
				ValidFrom: r.now.Add(-time.Hour), ValidUntil: r.now.Add(24 * time.Hour), Grants: []mandate.Grant{{Action: "refund"}},
				Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}}}
			if err := r.store.Issue(context.Background(), zero, "alice"); err != nil {
				t.Fatal(err)
			}
		}
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": c.cards})
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		for _, card := range jsonObjects(out["cards"]) {
			g := jsonObjects(card["grants"])[0]
			if g["gate"] != c.gate {
				t.Errorf("%s, %s: the row says %v (%v), want %s", name, card["id"], g["gate"], g["gate_why"], c.gate)
			}
			lines := mustJSON(t, card["lines"])
			if asks := strings.Contains(lines, words.Of(words.EN).EachCallAsks); asks != (c.gate == gateAsks) {
				t.Errorf("%s, %s: its lines: %s", name, card["id"], lines)
			}
		}
	}
}

// A taf that hands its work on never says it shares nothing: its hand-off line stands on the same card, so what it can't do is
// "anything else", though its own lines only look.
func TestATafThatHandsItsWorkOnCantSayItSharesNothing(t *testing.T) {
	lines, err := cardlines.Draw([]cardlines.Tool{{Category: "read", Action: "read_mail", App: "Outlook"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(lines)
	closed := func(d agentdrafts.D) string {
		for _, l := range categoryLinesView(d, nil, nil, words.Of(words.EN)) {
			if l["category"] == "closed" {
				return l["words"].(string)
			}
		}
		return ""
	}
	alone := agentdrafts.D{Lines: raw}
	if got := closed(alone); got != "It can't send, change or share anything." {
		t.Errorf("a new taf that only reads: %q", got)
	}
	handing := agentdrafts.D{Lines: raw, HandsTo: []agentdrafts.HandsTo{{AgentID: "billing-1", Name: "Billing"}}}
	if got := closed(handing); got != "It can't send, change or share anything else." {
		t.Errorf("a taf that hands its work on: %q", got)
	}
}
