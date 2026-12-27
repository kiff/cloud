package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
)

// spentHolds keeps what each Card has bought in the last 7 days, as the store reads it.
type spentHolds struct {
	*fakeHolds
	week map[string]int64
	err  error
}

func (s *spentHolds) SpentBy(_ context.Context, _ string, ids []string, currency string, _ purchase.Limits) (out purchase.Spent, err error) {
	for _, id := range ids {
		if currency == "EUR" {
			out.Week += s.week[id]
		}
	}
	return out, s.err
}

// Invariant: a purchase's terms that come back on a Card of their own begin with what was bought, and say so before the yes
// Category: money, truth of what's signed
// Attack: €80 of €100 a week is bought, buying is taken away and brought back the same day, and the Card that comes back has €100 again
// Refused: what the ended Card bought counts on the one that comes back, and is said before its yes; where it can't be read, the change isn't served
func TestAPurchasesTotalComesBackAsItWasLeft(t *testing.T) {
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	holds := &spentHolds{fakeHolds: &fakeHolds{}, week: map[string]int64{}}
	yaml := rulesYAML + "  - name: browse_pay_vqdf\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, france, WithMandatesCardPays(func(_, _ string) bool { return true }), WithMandatesPurchaseHolds(holds),
		WithMandatesToolTitles(classedTools{"browse_pay_vqdf": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true}, "read_charge": {Class: mandate.ClassRead, Known: true, HandsOutRead: true}}))
	const first = "Buys up to €5 a purchase without asking you"
	body := func(rules ...any) map[string]any {
		actions := []any{}
		for _, x := range rules {
			actions = append(actions, map[string]any{"tool": x.(map[string]any)["tool"], "action": x.(map[string]any)["tool"]})
		}
		return map[string]any{"agent_id": "shop", "label": "Shop", "rules": rules, "actions": actions,
			"deliver_to": map[string]any{"name": "Ana Roy", "line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}}
	}
	budget := map[string]any{"tool": "browse_pay_vqdf", "each_call": "runs", "limits": []any{map[string]any{"of": "sum(total)", "most": 500, "window": "each", "past": "asks", "currency": "EUR"}, map[string]any{"of": "sum(total)", "most": 10000, "window": "rolling_7d", "past": "asks", "currency": "EUR"}},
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
		t.Fatalf("at first: %s, asks anyway %v", said, shown["asks_anyway"])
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
	card, _ := buying()
	if p := card.Grants[0].Purchase; p.Mode != mandate.PurchaseAsksAbove || p.AloneUpTo != 500 || p.PerWeek != 10000 {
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
	// A budget is given anew and bought by, and then it's back to the first: the Card that this change itself ends counts as the one that ended before.
	holds.err = nil
	made(body(budget, look))
	in, _ := buying()
	if in.ID == "" || in.ID == card.ID {
		t.Fatalf("the budget anew: %q", in.ID)
	}
	holds.week[in.ID] = 1500
	rr = do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", back)
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated {
		t.Fatalf("back once more: %d %s", rr.Code, rr.Body)
	}
	if said := mustJSON(t, d["category_lines"]); !strings.Contains(said, "Already counted: €95 of €100") {
		t.Errorf("what the Card that goes with this change bought isn't said: %s", said)
	}
}

// Invariant: a figure that moves is said as the two figures, and what's counted under it is no part of either
// Category: truth of what's said
// Attack: "up to €100 → up to €200, Already counted: €80 of €200", which reads as a limit of its own that came
func TestAPurchasesMovedFigureLeavesOutWhatIsCounted(t *testing.T) {
	week := func(most, bought int64) *cardwords.Purchase {
		return &cardwords.Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 500, PerWeek: most, Categories: []string{"book_stores"}, Bought: &cardwords.Bought{Week: bought}}
	}
	gone, moved, err := purchaseGone(week(10000, 0), week(20000, 8000), wordsIn("en"))
	if want := []string{"up to €100 in any 7 days → up to €200 in any 7 days"}; err != nil || len(gone) != 0 || !slices.Equal(moved, want) {
		t.Errorf("gone %q, moved %q, %v, want %q", gone, moved, err, want)
	}
}
