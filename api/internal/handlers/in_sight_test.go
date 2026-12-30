package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a line on what the agent does by itself that can't be taken back is marked to stay in sight, with its figures; no other is
// Category: truth of what's signed
// Attack: an approval shows one sentence and opens the rest on a tap, and somebody says yes to mail that goes by itself, or to €100 a week, unseen
// Refused: KIFF marks the line from the tool's class and what the Cards make of its calls, so no app decides it, and none by a name
func TestWhatGoesByItselfForGoodStaysInSight(t *testing.T) {
	t.Parallel()
	inSight := func(lines any) (in, out []string) {
		each, _ := lines.([]any)
		for _, l := range each {
			l := l.(map[string]any)
			if l[inSightKey] == true {
				in = append(in, l["words"].(string))
			} else {
				out = append(out, l["words"].(string))
			}
		}
		return in, out
	}
	look := map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "mystery_tool"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}
	const twenty = "update note: 20 calls a day, UTC, then it asks you"
	for name, c := range map[string]struct {
		class tooloutcome.ToolClass
		count int
		want  []string
	}{
		"a booking with no guests": {tooloutcome.ToolClass{Class: "irreversible", Sheds: true, HandsOut: true, HandsOutRead: true}, 20, nil},
		"a plain change":           {tooloutcome.ToolClass{Class: "write", HandsOutRead: true}, 20, nil},
		"can't be undone":          {tooloutcome.ToolClass{Class: "irreversible", HandsOutRead: true}, 20, []string{"Add or change something in Diary: goes ahead", twenty}},
		"a delete":                 {tooloutcome.ToolClass{Class: "delete", HandsOutRead: true}, 20, []string{"Delete something in Diary: goes ahead", twenty}},
		"mail to one address":      {tooloutcome.ToolClass{Class: "irreversible", HandsOutRead: true, Reaches: &tooloutcome.Reaches{Sends: true, Only: []string{"ana@customer.example"}}}, 20, []string{"Send with Diary: goes ahead", "update note · only to: ana@customer.example", twenty}},
		"mail to anybody":          {tooloutcome.ToolClass{Class: "irreversible", HandsOutRead: true, Reaches: &tooloutcome.Reaches{Sends: true, Anyone: true}}, 20, nil},
		"a delete that asks":       {tooloutcome.ToolClass{Class: "delete", HandsOutRead: true}, 0, nil},
		"no class found":           {tooloutcome.ToolClass{}, 20, nil}, // nothing of it goes ahead
	} {
		c.class.Known, c.class.AppName = true, "Diary"
		grant := map[string]any{"action": "update_note"}
		if c.class.Class != "write" && c.class.Class != "" { // a Card opens what's more than that
			grant["opens"] = []map[string]any{{"class": c.class.Class}}
		}
		classes := classedTools{"mystery_tool": {Class: "read", Known: true, HandsOutRead: true, AppName: "Outlook"}}
		if c.class.Class != "" { // with none, KIFF has nothing on the tool at all
			classes["update_note"] = c.class
		}
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classes))
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{
			map[string]any{"id": "rae-dates", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{grant},
				"aggregates": []map[string]any{{"quantity": "count", "limit": c.count, "window": "calendar_day"}}}, look}})
		var out map[string]any
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || out["category_lines"] == nil {
			t.Fatalf("%s: %d %v", name, rr.Code, out)
		}
		if out[saysInSightKey] != true {
			t.Errorf("%s: a new agent's draft doesn't say that its lines are marked", name)
		}
		in, rest := inSight(out["category_lines"])
		if !slices.Equal(in, c.want) {
			t.Errorf("%s: in sight %q, want %q; the rest %q", name, in, c.want, rest)
		}
	}

	// A mail that asks is said once, as a mail: not under what's shared beside it.
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"mystery_tool": {Class: "read", Known: true, HandsOutRead: true, AppName: "Outlook"},
		"update_note": {Class: "irreversible", Known: true, HandsOut: true, HandsOutRead: true, AppName: "Outlook", Reaches: &tooloutcome.Reaches{Sends: true, Anyone: true}}}))
	var mail map[string]any
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{look,
		map[string]any{"id": "rae-dates", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "update_note", "opens": []map[string]any{{"class": "irreversible"}}}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}}})
	_ = json.Unmarshal(rr.Body.Bytes(), &mail)
	if in, rest := inSight(mail["category_lines"]); len(in) > 0 || !slices.Contains(rest, "Send with Outlook: asks you first") || slices.ContainsFunc(rest, func(l string) bool { return strings.HasPrefix(l, "Share something") }) {
		t.Errorf("a mail to anybody: in sight %q, the rest %q", in, rest)
	}

	// A budget the agent spends by itself.
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	yaml := rulesYAML + "  - name: browse_pay_vqdf\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
	for _, each := range []string{"runs", "asks"} {
		r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, france, WithMandatesCardPays(func(_, _ string) bool { return true }), WithMandatesPurchaseHolds(&spentHolds{fakeHolds: &fakeHolds{}, week: map[string]int64{}}),
			WithMandatesToolTitles(classedTools{"browse_pay_vqdf": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true}, "read_charge": {Class: mandate.ClassRead, Known: true, HandsOutRead: true}}))
		pay := map[string]any{"tool": "browse_pay_vqdf", "each_call": each, "purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"book_stores"}}}
		pay["limits"] = []any{map[string]any{"of": "sum(total)", "most": 10000, "window": "rolling_7d", "past": "asks", "currency": "EUR"}}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "shop", "label": "Shop", "rules": []any{pay, map[string]any{"tool": "read_charge", "each_call": "runs"}},
			"actions":    []any{map[string]any{"tool": "browse_pay_vqdf", "action": "browse_pay_vqdf"}, map[string]any{"tool": "read_charge", "action": "read_charge"}},
			"deliver_to": map[string]any{"name": "Ana Roy", "line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}})
		var out map[string]any
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || out["category_lines"] == nil {
			t.Fatalf("a budget, %s: %d %v", each, rr.Code, out)
		}
		in, rest := inSight(out["category_lines"])
		if alone := len(in) == 1 && strings.HasPrefix(in[0], "Buys by itself up to €100 in any 7 days"); alone != (each == "runs") || each == "asks" && len(in) > 0 {
			t.Errorf("a budget, each purchase %s: in sight %q; the rest %q", each, in, rest)
		}
		// Of its terms: how much, how it's paid, where, and that past those it asks; the address and KIFF's own stop open on a tap.
		var face []string
		for _, l := range out["category_lines"].([]any) {
			terms, _ := l.(map[string]any)["terms"].([]any)
			if kept, _ := inSight(terms); len(kept) > 0 {
				face = append(face, kept...)
			}
		}
		want := []string{"Buys by itself up to €100 in any 7 days, with no limit for each purchase", "pays only these ways, in this order: 1. a payment card made just for this order, on the shop's page",
			"past any of these limits, asks you each time", "only these kinds of shop: bookshops"}
		if each == "asks" {
			want = nil
		}
		if !slices.Equal(face, want) {
			t.Errorf("a budget, each purchase %s: on the face %q, want %q", each, face, want)
		}
	}
}

// Invariant: a tool whose class KIFF can't find any more counts as one that can't be undone, on a card drawn while it had one
// Category: truth of what's signed
// Attack: a card says that a plain change goes ahead; the tool's class goes before its yes, and an app folds the line away as one that can be undone
// Refused: that line and its figure are marked to stay in sight, where they weren't while the class was there; on a card drawn without one, nothing of it goes ahead
func TestALineStaysInSightOnceItsToolsClassIsGone(t *testing.T) {
	t.Parallel()
	read := tooloutcome.ToolClass{Class: "read", Known: true, HandsOutRead: true, AppName: "Outlook"}
	r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"mystery_tool": read,
		"update_note": {Class: "write", Known: true, HandsOutRead: true, AppName: "Diary"}}))
	count := []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{
		map[string]any{"id": "rae-dates", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "update_note"}}, "aggregates": count},
		map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "mystery_tool"}}, "aggregates": count}}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	marked := func() (in []string) {
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
		var out map[string]any
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || out[saysInSightKey] != true {
			t.Fatalf("%d %v", rr.Code, out)
		}
		for _, l := range out["category_lines"].([]any) {
			if l := l.(map[string]any); l[inSightKey] == true {
				in = append(in, l["words"].(string))
			}
		}
		return in
	}
	if in := marked(); len(in) > 0 {
		t.Errorf("a plain change: in sight %q", in)
	}
	r.h.titles = classedTools{"mystery_tool": read}
	if in := marked(); len(in) != 2 || !strings.HasPrefix(in[0], "Add or change something") || !strings.HasPrefix(in[1], "update note: 20 calls a day") {
		t.Errorf("its class gone: in sight %q", in)
	}
}
