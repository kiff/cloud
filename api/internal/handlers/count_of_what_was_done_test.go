package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a person's count is of what was done from the next change they sign on, with KIFF's own stop beside it, and nothing about that reads as more
// Category: authority, truth of what's signed
// Attack: a Card from before counts tries; its change is refused, says that a limit goes, or comes back with no stop on what's tried
// Refused: each change is taken, and the next one after it; their figure is what they read, and KIFF's stop stands under Details
func TestACountIsOfWhatWasDoneFromTheNextChangeOn(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: rulesYAML}, WithMandatesToolTitles(classedTools{
		"post_message": tooloutcome.ToolClass{Class: mandate.ClassWrite, Known: true, HandsOutRead: true}}))
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	count := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}
	if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "older", TenantID: "t1", Subject: "rae", Domain: "gateway", OnExceed: mandate.OnExceedRefuse,
		Grants: []mandate.Grant{{Action: "post_message"}}, Aggregates: []mandate.Aggregate{count}, ValidFrom: r.now.AddDate(0, -1, 0), Location: "UTC"}, "alice"); err != nil {
		t.Fatal(err)
	}
	const stop = "If it ever runs far more than usual in a day, KIFF stops it."
	for _, most := range []int{4, 3} {
		rr := do(t, r.mux, coach, http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae",
			"actions": []any{map[string]any{"tool": "post_message", "action": "post_message"}},
			"rules": []any{map[string]any{"tool": "post_message", "each_call": "runs", "limits": []any{
				map[string]any{"of": "count", "most": most, "window": "calendar_day", "past": "refused"}}}}})
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
			t.Fatalf("%d a day: %d %s", most, rr.Code, rr.Body)
		}
		if d["widens"] != nil {
			t.Errorf("%d a day reads as more: %v", most, d["widens"])
		}
		path := "/v1/me/agent-drafts/" + fmtAny(d["id"])
		rr = doApproved(t, r.mux, admin(), http.MethodPost, path+"/complete", map[string]any{"version": d["version"], "suggested": []any{}})
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("completed: %d %s", rr.Code, rr.Body)
		}
		var folded, open []string
		for _, l := range jsonObjects(d["category_lines"]) {
			if l["folded"] == true {
				folded = append(folded, jsonStr(l["words"]))
			} else {
				open = append(open, jsonStr(l["words"]))
			}
		}
		if !slices.Contains(folded, stop) || slices.Contains(open, stop) {
			t.Errorf("under Details: %q; in sight: %q", folded, open)
		}
		if want := fmtAny(most) + " calls a day"; !slices.ContainsFunc(open, func(l string) bool { return strings.Contains(l, want) }) {
			t.Errorf("%q isn't in sight: %q", want, open)
		}
		if rr = doApproved(t, r.mux, admin(), http.MethodPost, path+"/confirm", map[string]any{"version": d["version"]}); rr.Code != http.StatusOK {
			t.Fatalf("confirmed: %d %s", rr.Code, rr.Body)
		}
		ms, err := r.store.List(t.Context(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		ms = slices.DeleteFunc(ms, func(m mandate.Mandate) bool { return m.Subject != "rae" || !m.Active(r.now) })
		if len(ms) != 1 || len(ms[0].Aggregates) != 2 {
			t.Fatalf("in force: %+v", ms)
		}
		theirs, own := ms[0].Aggregates[0], ms[0].Aggregates[1]
		if theirs.Limit != int64(most) || theirs.EffectiveMeasure() != mandate.MeasureEffects || !own.Guard() || own.EffectiveMeasure() != mandate.MeasureAttempts {
			t.Errorf("in force: %+v, %+v", theirs, own)
		}
	}
}

// Invariant: KIFF's own stop stands under Details only where a limit of its person's own stands beside it, on each Card it's said of
// Category: truth of what's signed
// Attack: one Card has a figure and another only KIFF's stop; the sentence is the same, so the one that's the only limit is folded away
// Refused: the sentence is in sight, whichever Card says it first
func TestTheOnlyLimitOfACardIsNeverFolded(t *testing.T) {
	const stop = "KIFF stops it"
	drawn, err := json.Marshal([]cardlines.Line{{Category: "read", Group: cardlines.GoesAhead}})
	if err != nil {
		t.Fatal(err)
	}
	beside, alone := cardTerm{Said: cardwords.Said{Words: stop, Folded: true}, card: "a"}, cardTerm{Said: cardwords.Said{Words: stop}, card: "b"}
	for name, c := range map[string]struct {
		terms []cardTerm
		want  any
	}{"beside a figure": {[]cardTerm{beside}, true}, "alone": {[]cardTerm{alone}, nil}, "both": {[]cardTerm{beside, alone}, nil}, "both, the other way": {[]cardTerm{alone, beside}, nil}} {
		v := map[string]any{"category_lines": []map[string]any{{"category": "read", "group": cardlines.GoesAhead, "words": "Look"}}}
		withTerms(v, drawn, c.terms, nil)
		var said []map[string]any
		for _, l := range v["category_lines"].([]map[string]any) {
			if l["words"] == stop {
				said = append(said, l)
			}
		}
		if len(said) != 1 || said[0]["folded"] != c.want {
			t.Errorf("%s: %v", name, said)
		}
	}
}
