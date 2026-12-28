package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
)

// Invariant: "up to €100 a week, by yourself" is one Card, whose first line says so; and terms that come back begin with what was bought
// Category: money, truth of what's signed
// Attack: somebody gives a budget and no figure for one purchase, and is asked each time; or €80 of it is bought, the budget is taken away
// and brought back the same day, and the Card that comes back has €100 again and says nothing
// Refused: what the ended Card bought counts on the one that comes back, and is said before its yes; where it can't be read, the change isn't served
func TestABudgetBuysByItselfAndComesBackAsItWasLeft(t *testing.T) {
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	holds := &spentHolds{fakeHolds: &fakeHolds{}, week: map[string]int64{}}
	yaml := rulesYAML + "  - name: browse_pay_vqdf\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, france, WithMandatesCardPays(func(_, _ string) bool { return true }), WithMandatesPurchaseHolds(holds),
		WithMandatesToolTitles(classedTools{"browse_pay_vqdf": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true}, "read_charge": {Class: mandate.ClassRead, Known: true, HandsOutRead: true}}))
	const first = "Buys by itself up to €100 in any 7 days, with no limit for each purchase"
	body := func(rules ...any) map[string]any {
		actions := []any{}
		for _, x := range rules {
			actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
		}
		return map[string]any{"agent_id": "shop", "label": "Shop", "rules": rules, "actions": actions,
			"deliver_to": map[string]any{"name": "Ana Roy", "line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}}
	}
	budget := map[string]any{"tool": "browse_pay_vqdf", "each_call": "runs", "limits": []any{map[string]any{"of": "sum(total)", "most": 10000, "window": "rolling_7d", "past": "asks", "currency": "EUR"}},
		"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"book_stores"}}}
	look := map[string]any{"tool": "read_charge", "each_call": "runs"}
	made := func(b map[string]any) map[string]any {
		t.Helper()
		var out map[string]any
		_ = json.Unmarshal(doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b).Body.Bytes(), &out)
		b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b)
		if rr.Code != http.StatusCreated {
			t.Fatalf("made: %d %s", rr.Code, rr.Body)
		}
		return out
	}
	shown := made(body(budget, look))
	if said := mustJSON(t, shown["category_lines"]); !strings.Contains(said, first) || shown["asks_anyway"] != nil && len(jsonObjects(shown["asks_anyway"])) > 0 {
		t.Fatalf("a budget alone: %s, asks anyway %v", said, shown["asks_anyway"])
	}
	buying := func() (in mandate.Mandate, ended []string) {
		t.Helper()
		ms, err := r.store.List(t.Context(), "t1")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Purchase != nil }) {
				if m.Active(r.now) {
					in = m
				} else {
					ended = append(ended, m.ID)
				}
			}
		}
		return in, ended
	}
	// Beside it: Coach's own idea of the total reads as that, in the Card's own words; and what isn't a total never lets one go.
	read := func(change func(rule map[string]any)) map[string]any {
		t.Helper()
		rule := map[string]any{}
		for k, v := range budget {
			rule[k] = v
		}
		change(rule)
		b := body(rule, look)
		b["agent_id"] = "another"
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		out["code"] = rr.Code
		return out
	}
	figure := func(most int, window, past string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "window": window, "past": past, "currency": "EUR"}
	}
	for name, limits := range map[string][]any{"no figure at all": nil, "a figure for one, and no total": {figure(500, "each", "asks")},
		"a count alone": {map[string]any{"of": "count", "most": 3, "window": "calendar_day", "past": "asks"}}, "a total that refuses": {figure(10000, "rolling_7d", "refused")}} {
		out := read(func(rule map[string]any) { rule["limits"] = limits })
		if said := mustJSON(t, out["category_lines"]); out["code"] != http.StatusOK || strings.Contains(said, "by itself") || strings.Contains(said, "without asking") || !strings.Contains(said, "asks you each time") {
			t.Errorf("%s: %v %s", name, out["code"], said)
		}
	}
	if out := read(func(rule map[string]any) {
		rule["limits"] = []any{figure(10000, "each", "asks"), figure(10000, "rolling_7d", "asks")}
	}); out["code"] != http.StatusUnprocessableEntity || !strings.Contains(mustJSON(t, out), "leave it out") {
		t.Errorf("a figure for each that is the total: %v", out)
	}
	card, _ := buying()
	if p := card.Grants[0].Purchase; p.Mode != mandate.PurchaseAsksAbove || p.AloneUpTo != 10000 || p.PerWeek != 10000 {
		t.Fatalf("the Card: %+v", p)
	}
	revs, err := r.store.Revisions(t.Context(), "t1", card.ID)
	if err != nil {
		t.Fatal(err)
	}
	holds.week[card.ID] = 8000
	without := body(look)
	delete(without, "deliver_to") // nothing is delivered where nothing buys
	made(without)
	if in, ended := buying(); in.ID != "" || !slices.Contains(ended, card.ID) {
		t.Fatalf("the budget goes: in force %q, ended %v", in.ID, ended)
	}
	back := map[string]any{"agent_id": "shop", "label": "Shop, version 1", "revisions": []any{map[string]any{"id": card.ID, "revision": latestRevision(revs)}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", back)
	var d map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated || d["status"] != "draft" || d["confirm_key"] != "critical" {
		t.Fatalf("going back: %d %s", rr.Code, rr.Body)
	}
	for _, want := range []string{first, "Already counted: €80 of €100"} {
		if said := mustJSON(t, d["category_lines"]); !strings.Contains(said, want) {
			t.Errorf("what comes back doesn't say %q: %s", want, said)
		}
	}
	if strings.Contains(mustJSON(t, d["cards"]), beginsKey) {
		t.Errorf("a Card's own body carries what it begins with: %s", mustJSON(t, d["cards"]))
	}
	// The next purchase counts it too, by the same list.
	all, err := r.store.List(t.Context(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	now := mandate.Mandate{ID: "card-new", Subject: "shop"}
	if ids := mandate.BoughtBefore(all, now, "browse_pay_vqdf", "EUR", nil, r.now); !slices.Equal(ids, []string{card.ID}) {
		t.Errorf("counted before it: %v", ids)
	}
	holds.err = errors.New("away")
	if rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+jsonStr(d["id"]), nil); rr.Code != http.StatusServiceUnavailable {
		t.Errorf("what was bought can't be read, and the change is served: %d %s", rr.Code, rr.Body)
	}
}
