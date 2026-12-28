package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardrules"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a Card says it buys without asking only where KIFF pays what a Card decides
// Category: money, truth
// Attack: a Card that buys within limits, or alone up to a figure, is issued straight by its owner, or for an account KIFF
// doesn't pay for; they read "without asking you", and nothing is ever bought
// Refused: by name, with the mode to send, on every way in; taken only for the account it's opened for
func TestACardBuysWithoutAskingOnlyWhereKIFFPaysIt(t *testing.T) {
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	card := func(rule map[string]any) map[string]any {
		rule["currency"], rule["categories"] = "EUR", []string{"stationery_stores_office_and_school_supply_stores"}
		return map[string]any{"id": "shop-buys", "subject": "shop", "domain": "gateway",
			"grants":     []map[string]any{{"action": "browse_pay_vqdf", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}
	}
	within := func() map[string]any { return card(map[string]any{"mode": "within_limits", "per_week": 20000}) }
	above := func() map[string]any {
		return card(map[string]any{"mode": "asks_above", "alone_up_to": 3000, "per_month": 20000})
	}
	for name, opt := range map[string]MandatesOption{
		"said of nobody":          func(*MandatesHandler) {},
		"said of another account": WithMandatesCardPays(func(tenant, _ string) bool { return tenant == "another" }),
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, france, opt)
		for _, c := range []map[string]any{within(), above()} {
			rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", c)
			if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "KIFF doesn't pay such a purchase in EUR yet") || !strings.Contains(rr.Body.String(), "ask_each_time") {
				t.Errorf("%s: %d %s", name, rr.Code, rr.Body.String())
			}
		}
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card(map[string]any{"mode": "ask_each_time", "per_week": 20000})); rr.Code != http.StatusCreated {
			t.Errorf("%s, one that asks each time: %d %s", name, rr.Code, rr.Body.String())
		}
	}
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, france, WithMandatesCardPays(func(tenant, currency string) bool { return tenant == admin().Tenant && currency == "EUR" }))
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", above())
	if rr.Code != http.StatusCreated {
		t.Fatalf("the account KIFF pays for: %d %s", rr.Code, rr.Body.String())
	}
	// In another currency than the one KIFF's own stop counts in, each purchase would ask, so no Card says that it buys alone.
	dollars := above()
	dollars["id"] = "shop-dollars"
	dollars["grants"].([]map[string]any)[0]["purchase"].(map[string]any)["currency"] = "USD"
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", dollars); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "KIFF doesn't pay such a purchase in USD yet") {
		t.Errorf("alone, in dollars: %d %s", rr.Code, rr.Body.String())
	}
	got := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil).Body.String()
	for _, want := range []string{`"mode":"asks_above"`, `"alone_up_to":3000`, `"per_month":20000`} {
		if !strings.Contains(got, want) {
			t.Errorf("the Card in force doesn't say %s: %s", want, got)
		}
	}
}

// Invariant: "up to €30 by yourself, and above that ask me" is signed as that only where KIFF pays it, in lines that say both
// halves and the total; for anybody else the same rule is a Card that asks for every purchase, and its lines say so
// Category: money, truth
// Attack: the assistant's rule makes a Card that buys alone for an account that isn't on the list; the line leaves out what
// happens past the figure; a total for a month that was the assistant's idea is said as a day's; the account goes off the list
// between the reading and the yes, and the Card is signed all the same
// Refused: off the list every purchase asks; the lines say each figure over its own time; the yes is refused, by name
func TestUpToAFigureByItselfIsSignedOnlyWhereItsPaid(t *testing.T) {
	paid := true
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: browserPayYAML}},
		WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
			return purchase.Availability{Available: true, Country: "FR"}, nil
		}),
		WithMandatesCardPays(func(tenant, currency string) bool { return paid && tenant == admin().Tenant && currency == "EUR" }),
		WithMandatesToolTitles(classedTools{"browse_pay_vqdf": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true}}))
	money := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "currency": "EUR", "window": window, "past": "asks"}
	}
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	send := func(id auth.Identity, path string, body map[string]any) map[string]any {
		t.Helper()
		rr := do(t, r.mux, id, http.MethodPost, path, body)
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code/100 != 2 {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		return d
	}
	limits := []any{money(3000, "each"), money(20000, "rolling_30d")}
	draft := func(ideas ...any) (map[string]any, string) {
		t.Helper()
		d := send(coach, "/v1/me/agent-drafts", map[string]any{"agent_id": "shop", "label": "Shop",
			"actions": []any{map[string]any{"tool": "buy", "action": "browse_pay_vqdf"}},
			"rules": []any{map[string]any{"tool": "buy", "each_call": "runs", "limits": limits,
				"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}}}})
		d = send(admin(), "/v1/me/agent-drafts/"+d["id"].(string)+"/complete", map[string]any{"version": d["version"],
			"suggested":  append([]any{}, ideas...),
			"deliver_to": map[string]any{"line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}})
		return d, mustJSON(t, d["category_lines"]) + mustJSON(t, d["cards"])
	}
	confirm := func(d map[string]any) int {
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]}).Code
	}

	paid = false
	off, drawn := draft()
	if h := jsonObjects(off["holds"])[0]; h["each_call"] != "asks" {
		t.Errorf("off the list, held: %s", mustJSON(t, h))
	}
	if !strings.Contains(drawn, "Buys: asks you each time") || strings.Contains(drawn, "without asking") {
		t.Errorf("off the list, the lines say: %s", drawn)
	}

	paid = true
	// Coach's own figure for one purchase is said as what it buys without asking, and never as a cap.
	if _, own := draft(map[string]any{"tool": "buy", "limit": 0}); !strings.Contains(own, "Coach's suggestion: Buys up to €30 a purchase without asking you") {
		t.Errorf("the figure it buys alone up to, where it was Coach's idea: %s", own)
	}
	// So is its own total, where nobody gave a figure for one purchase: as the Card's own first line, and never as a limit beside it.
	both := limits
	limits = []any{money(20000, "rolling_30d")}
	if _, own := draft(map[string]any{"tool": "buy", "limit": 0}); !strings.Contains(own, "Coach's suggestion: Buys by itself up to €200 in any 30 days, with no limit for each purchase") {
		t.Errorf("the total it buys inside, where it was Coach's idea: %s", own)
	}
	limits = both
	// The kinds of shop a Card must name, picked by Coach, are said as its suggestion, and nothing else is.
	const kinds = "Coach's suggestion: only these kinds of shop: stationery shops"
	if d, own := draft(map[string]any{"tool": "buy", "kinds": true}); !strings.Contains(own, kinds) || strings.Count(own, "Coach's suggestion") != strings.Count(own, kinds) {
		t.Errorf("the kinds of shop, where they were Coach's idea: %s", own)
	} else if mustJSON(t, jsonObjects(d["holds"])[0]["suggested"]) != "null" {
		t.Errorf("the pay itself is held as Coach's idea: %s", mustJSON(t, d["holds"]))
	}
	// One that its owner named stands beside what they typed for it, and as no idea of Coach's.
	const stationery = "stationery_stores_office_and_school_supply_stores"
	if _, own := draft(map[string]any{"tool": "buy", "kind": stationery, "words": "from paper shops only"}); !strings.Contains(own, `Your words \"from paper shops only\": stationery shops`) || strings.Contains(own, "Coach's suggestion") {
		t.Errorf("the kind of shop its owner named: %s", own)
	}
	d, drawn := draft(map[string]any{"tool": "buy", "limit": 1})
	if strings.Contains(drawn, "Coach's suggestion: only these kinds") {
		t.Errorf("kinds of shop its owner named read as Coach's: %s", drawn)
	}
	rules := []cardrules.Rule{{Tool: "buy", Purchase: &cardrules.Purchase{Currency: "EUR", Categories: []string{stationery}}, Limits: []cardrules.Limit{{}}}, {Tool: "look"}}
	first := 0
	for _, bad := range []ruleMark{{Tool: "buy", Kinds: true, Limit: &first}, {Tool: "buy", Kinds: true, Words: "pens"}, {Tool: "look", Kinds: true},
		{Tool: "buy", Kind: stationery}, {Tool: "buy", Kind: "book_stores", Words: "bookshops"}, {Tool: "look", Kind: stationery, Words: "pens"},
		{Tool: "buy", Kind: stationery, Words: "pens", Limit: &first}, {Tool: "buy", Kind: stationery, Words: "pens", Kinds: true}, {Tool: "buy", Kind: stationery, Words: strings.Repeat("a", 121)}} {
		if marksRefusal([]ruleMark{bad}, rules) == "" {
			t.Errorf("taken: %+v", bad)
		}
	}
	two := []cardrules.Rule{{Tool: "buy", Purchase: &cardrules.Purchase{Currency: "EUR", Categories: []string{stationery, "book_stores"}}}}
	theirs := []ruleMark{{Tool: "buy", Kind: stationery, Words: "paper shops"}, {Tool: "buy", Kind: "book_stores", Words: "bookshops"}}
	if why := marksRefusal(theirs, two); why != "" {
		t.Errorf("two kinds of shop, each with its owner's words: %s", why)
	}
	for _, bad := range [][]ruleMark{theirs[:1], {theirs[0], theirs[0]}, append([]ruleMark{{Tool: "buy", Kinds: true}}, theirs...)} {
		if marksRefusal(bad, two) == "" {
			t.Errorf("taken: %+v", bad)
		}
	}
	if why := marksRefusal([]ruleMark{{Tool: "buy", Kinds: true}, {Tool: "buy"}, {Tool: "buy", Limit: &first}}, rules); why != "" {
		t.Errorf("a purchase's tool, a figure of it and its kinds of shop, each marked: %s", why)
	}

	for _, want := range []string{"Buys up to €30 a purchase without asking you", "up to €200 in any 30 days", "past any of these limits, asks you each time", "Coach's suggestion: up to €200 in any 30 days"} {
		if !strings.Contains(drawn, want) {
			t.Errorf("%q isn't on the lines they sign: %s", want, drawn)
		}
	}
	// What the Cards hold, as it's compared with what was agreed: it runs, and past each figure it asks.
	h := jsonObjects(d["holds"])[0]
	if limits := mustJSON(t, h["limits"]); h["each_call"] != "runs" || strings.Count(limits, `"past":"asks"`) != 2 || !strings.Contains(limits, `"most":3000`) || !strings.Contains(limits, `"window":"rolling_30d"`) {
		t.Errorf("held: %s", mustJSON(t, h))
	}
	// No line beside it says that it asks each time, nor any that the one of a purchase takes back.
	for _, untrue := range []string{"Money: asks you first", "Each call asks you first", "asks you each time · pays"} {
		if strings.Contains(drawn, untrue) {
			t.Errorf("a line says %q of a Card that buys by itself: %s", untrue, drawn)
		}
	}
	// The apps draw it as going ahead inside its limits, which are its owner's and not KIFF's own stop.
	if g := jsonObjects(jsonObjects(d["cards"])[0]["grants"])[0]; g["gate"] != "limits" || g["gate_why"] != nil || g["gate_limit"] != nil {
		t.Errorf("its gate: %v, why %v, limit %v", g["gate"], g["gate_why"], g["gate_limit"])
	}
	paid = false
	if code := confirm(d); code == http.StatusOK {
		t.Error("signed after the account went off the list")
	}
	paid = true
	if code := confirm(d); code != http.StatusOK {
		t.Fatalf("confirm: %d", code)
	}
	got := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil).Body.String()
	for _, want := range []string{`"mode":"asks_above"`, `"alone_up_to":3000`, `"per_month":20000`} {
		if !strings.Contains(got, want) {
			t.Errorf("the Card in force doesn't say %s: %s", want, got)
		}
	}
	// Off the list with its Card in force: every purchase asks, so the Card says that, and its owner's terms stay as they are.
	paid = false
	var list map[string]any
	if err := json.Unmarshal(do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil).Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	now := jsonObjects(list["mandates"])[0]
	lines, g := mustJSON(t, now["lines"]), jsonObjects(now["grants"])[0]
	if g["gate"] != "asks" || !strings.Contains(lines, "Buys: asks you each time") || strings.Contains(lines, "without asking") || strings.Contains(lines, "€200") {
		t.Errorf("off the list, a Card in force: gate %v, %s", g["gate"], lines)
	}
	if kept := mustJSON(t, g["purchase"]); !strings.Contains(kept, `"mode":"asks_above"`) || !strings.Contains(kept, `"alone_up_to":3000`) || !strings.Contains(kept, `"per_month":20000`) {
		t.Errorf("what they signed is served as %s", kept)
	}
}
