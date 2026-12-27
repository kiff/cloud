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
)

// Invariant: a purchase's terms that come back on a Card of their own begin at nought, and that's said and waits for the strong key
// Category: money, truth of what's signed
// Attack: €95 of €100 a week is bought, buying is taken away, given again, and its person goes back to the first version: €100 more go by
// themselves on one tap, with nothing said of more
// Refused: the change says that the limit's count starts again, with the Card's own terms, and one tap isn't its yes
func TestAPurchasesWayBackSaysThatItsCountStartsAgain(t *testing.T) {
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	yaml := rulesYAML + "  - name: browse_pay_vqdf\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, france, WithMandatesCardPays(func(_, _ string) bool { return true }),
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
	without := body(look)
	delete(without, "deliver_to") // nothing is delivered where nothing buys
	made(without)
	if in, ended := buying(); in.ID != "" || !slices.Contains(ended, card.ID) {
		t.Fatalf("buying goes: in force %q, ended %v", in.ID, ended)
	}
	made(body(budget, look))
	if in, _ := buying(); in.ID == "" || in.ID == card.ID {
		t.Fatalf("given again, on a Card of its own: %q", in.ID)
	}
	back := map[string]any{"agent_id": "shop", "label": "Shop, version 1", "revisions": []any{map[string]any{"id": card.ID, "revision": latestRevision(revs)}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/restore", back)
	var d map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code != http.StatusCreated || d["status"] != "draft" || d["confirm_key"] != "critical" {
		t.Fatalf("going back: %d %s", rr.Code, rr.Body)
	}
	const again = "Starts a limit's count again: up to €100 in any 7 days"
	if said := mustJSON(t, d["widens"]); !strings.Contains(said, again) || !strings.Contains(mustJSON(t, d["category_lines"]), again) {
		t.Errorf("what comes back doesn't say %q: %s", again, said)
	}
}
