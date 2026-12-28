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

// Invariant: a change that makes every purchase ask says nothing of more, and one that lets them go by themselves says it first
// Category: money, authority, truth of what's said
// Attack: "take away the limit of 5 euros for each purchase": each purchase asks from then on, and the card says "Raises" the week's
// limit and calls the page tool that the agent has today new
func TestAPurchasesChangeSaysOnlyWhatIsMore(t *testing.T) {
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	page := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}
	pages := browserPayYAML[strings.Index(browserPayYAML, "  - name: browse_checkout_vqdf"):strings.Index(browserPayYAML, "  - name: browse_pay_vqdf")]
	yaml := strings.Replace(browserPayYAML, pages, pages+strings.ReplaceAll(pages, "browse_checkout", "browse_act"), 1)
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: yaml}}, france, WithMandatesCardPays(func(_, _ string) bool { return true }),
		WithMandatesToolTitles(classedTools{"browse_pay_vqdf": {Class: mandate.ClassMoney, Known: true, HandsOutRead: true}, "browse_act_vqdf": page}))
	limit := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "window": window, "past": "asks", "currency": "EUR"}
	}
	body := func(buys, clicks string, limits ...any) map[string]any {
		return map[string]any{"agent_id": "shop", "label": "Shop", "deliver_to": map[string]any{"name": "Ana Roy", "line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"},
			"actions": []any{map[string]any{"tool": "pay", "action": "browse_pay_vqdf"}, map[string]any{"tool": "page", "action": "browse_act_vqdf"}},
			"rules": []any{map[string]any{"tool": "page", "each_call": clicks}, map[string]any{"tool": "pay", "each_call": buys, "limits": limits,
				"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}}}}
	}
	more := func(b map[string]any) []string {
		t.Helper()
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
		var out map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body)
		}
		b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
		var said []string
		for _, l := range jsonObjects(out["category_lines"]) {
			if l["category"] == moreCategory {
				said = append(said, jsonStr(l["words"]))
			}
		}
		return said
	}
	made := func(b map[string]any) string {
		t.Helper()
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b)
		var out map[string]any
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusCreated {
			t.Fatalf("made: %d %s", rr.Code, rr.Body)
		}
		return jsonStr(out["status"])
	}
	alone := func() map[string]any { return body("runs", "runs", limit(500, "each"), limit(10000, "rolling_7d")) }
	first := alone()
	more(first)
	made(first)
	asks := body("asks", "asks")
	if said := more(asks); len(said) != 0 {
		t.Errorf("each purchase asks now, and more is said: %q", said)
	}
	made(asks)
	back := alone()
	said := more(back)
	for _, want := range []string{"go by itself, where each call asked you first", "without asking you"} {
		if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("it buys by itself again, and %q isn't said: %q", want, said)
		}
	}
	for _, never := range []string{"Adds", "Raises"} {
		if slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, never) }) {
			t.Errorf("%q of what it had: %q", never, said)
		}
	}
}
