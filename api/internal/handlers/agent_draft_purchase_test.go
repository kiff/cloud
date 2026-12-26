package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/purchase"
)

// browserPayYAML is the gateway domain of a browser grant's checkout read and
// pay, as the gateway writes it: the pay declares no amount (KIFF counts its
// checkout's signed total), only the page it acts on.
const browserPayYAML = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: browse_checkout_vqdf
    allowed_states: [requested]
    parameters:
      - name: url
        type: string
    required_permissions: [tools.browse_checkout_vqdf]
    risk: medium
    approval: never
    executor: cloud.proxy
  - name: browse_pay_vqdf
    allowed_states: [requested]
    parameters:
      - name: url
        type: string
    required_permissions: [tools.browse_pay_vqdf]
    risk: medium
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.browse_checkout_vqdf, tools.browse_pay_vqdf]
`

// A taf that buys drafts its pay's grant with money opened and a purchase rule
// (asked each time, at most 5.00 EUR and 3 a day, in one category), its total a
// count: KIFF's mandate check takes it from a runtime's draft as from an owner.
// One that buys any of it without asking is refused however whole its rule is,
// since nothing pays what a Card decides.
// A pay limited by a sum of an amount it doesn't declare is refused, as is a
// purchase rule without money opened, each with KIFF's words.
func TestAgentDraftBuysUnderItsPurchaseRule(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML})
	const run1 = `{"id":"shop-buys","subject":"agt_shop","domain":"gateway",` +
		`"grants":[{"action":"browse_checkout_vqdf"},{"action":"browse_pay_vqdf","opens":[{"class":"money"}],` +
		`"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"]}}],` +
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
	submit := func(card string) (int, string) {
		var c any
		if err := json.Unmarshal([]byte(card), &c); err != nil {
			t.Fatal(err)
		}
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_shop", "label": "Shop", "cards": []any{c}})
		msg, _ := out["error"].(string)
		return code, msg
	}
	if code, msg := submit(run1); code != http.StatusCreated {
		t.Fatalf("run 1's Card: %d %s", code, msg)
	}
	for _, c := range []struct{ name, card, says string }{
		{"a sum on the pay", strings.Replace(run1, `"quantity":"count"`, `"quantity":"sum(amount)"`, 1), `sum(amount) sums "amount", which action browse_checkout_vqdf does not declare`},
		{"money not opened", strings.Replace(run1, `"opens":[{"class":"money"}],`, "", 1), "buying moves money, so the grant must open money"},
		{"no purchase rule", strings.Replace(run1, `,"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"]}`, "", 1),
			"browse_pay_vqdf pays a checkout, so its grant carries a purchase rule"},
		{"no purchase rule, no money", strings.Replace(strings.Replace(run1, `,"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"]}`, "", 1), `"opens":[{"class":"money"}],`, "", 1),
			"browse_pay_vqdf pays a checkout, so its grant carries a purchase rule"},
		{"within limits", strings.Replace(run1, `"ask_each_time"`, `"within_limits"`, 1), "mode within_limits buys without asking, and KIFF doesn't pay such a purchase in EUR yet"},
		{"alone up to a figure", strings.Replace(run1, `"ask_each_time"`, `"asks_above","alone_up_to":300,"per_week":2000`, 1), "mode asks_above buys without asking, and KIFF doesn't pay such a purchase in EUR yet"},
	} {
		if code, msg := submit(c.card); code != http.StatusBadRequest || !strings.Contains(msg, c.says) {
			t.Errorf("%s: %d %s", c.name, code, msg)
		}
	}
}

// Invariant: a Card that buys is only for a business Cards that buy are offered to
// Category: money
// Attack: a taf of a business outside the EEA, the UK and Gibraltar (or whose country the issuer hasn't verified yet,
// live) drafts or submits a Card with a purchase rule, and its owner signs it
// Refused: draftCards refuses the purchase rule with KIFF's words, before anything is stored; a Card without one is as before
func TestACardThatBuysIsRefusedWhereCardsThatBuyArentOffered(t *testing.T) {
	where := purchase.Availability{Country: "US", Why: purchase.WhyCountryNotServed}
	var asked []string
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, WithMandatesPurchaseCountry(func(_ context.Context, tenant string) (purchase.Availability, error) {
		asked = append(asked, tenant)
		return where, nil
	}))
	const buys = `{"id":"shop-buys","subject":"agt_shop","domain":"gateway",` +
		`"grants":[{"action":"browse_checkout_vqdf"},{"action":"browse_pay_vqdf","opens":[{"class":"money"}],` +
		`"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"]}}],` +
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
	const reads = `{"id":"shop-reads","subject":"agt_shop","domain":"gateway","grants":[{"action":"browse_checkout_vqdf"}],` +
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
	submit := func(card string) (int, string) {
		var c any
		if err := json.Unmarshal([]byte(card), &c); err != nil {
			t.Fatal(err)
		}
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_shop", "label": "Shop", "cards": []any{c}})
		msg, _ := out["error"].(string)
		return code, msg
	}
	if code, msg := submit(buys); code != http.StatusBadRequest || msg != "card 0: browse_pay_vqdf's purchase rule: Cards that buy aren't available yet for your business's country (United States)." {
		t.Fatalf("a business in the US: %d %s", code, msg)
	}
	if len(asked) != 1 || asked[0] == "" {
		t.Fatalf("asked for %v", asked)
	}
	where = purchase.Availability{Why: purchase.WhyCountryUnknown}
	if code, msg := submit(buys); code != http.StatusBadRequest || !strings.Contains(msg, "Cards that buy aren't available for this account yet.") {
		t.Fatalf("a country not known yet: %d %s", code, msg)
	}
	if code, msg := submit(reads); code != http.StatusCreated {
		t.Fatalf("a Card that doesn't buy: %d %s", code, msg)
	}
	// A Card issued directly, not through a draft, is held to the same: the check is in prepareCard, which every path takes.
	where = purchase.Availability{Country: "US", Why: purchase.WhyCountryNotServed}
	var card map[string]any
	if err := json.Unmarshal([]byte(buys), &card); err != nil {
		t.Fatal(err)
	}
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "browse_pay_vqdf's purchase rule: Cards that buy aren't available yet for your business's country (United States).") {
		t.Fatalf("a Card issued directly for a business in the US: %d %s", rr.Code, rr.Body.String())
	}
	// Purchases off for the account, or no connected account: refused where a purchase starts, so the Card is inert and
	// issued; the Card gate is the business's country.
	for _, why := range []string{purchase.WhyOff, purchase.WhyNoAccount} {
		where = purchase.Availability{Why: why}
		inert := map[string]any{}
		for k, v := range card {
			inert[k] = v
		}
		inert["id"] = "shop-buys-" + strings.ReplaceAll(why, "_", "-")
		inert["subject"] = "agt_inert_" + why // another agent's each: one Card that buys per agent
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", inert); rr.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", why, rr.Code, rr.Body.String())
		}
	}
	where = purchase.Availability{Available: true, Country: "FR"}
	if code, msg := submit(buys); code != http.StatusCreated {
		t.Fatalf("a business in France: %d %s", code, msg)
	}
}

// One Card that buys per agent: a draft adding a second Card with a purchase
// rule beside the one in force is refused, naming the Card to change; a draft
// that changes that Card under its own id (a revision) passes, and so does a
// new Card that doesn't buy.
// Category: authority
// Attack: a second buying Card drafted beside the one in force, its rule rebuilt from nothing, splitting the owner's room in two
func TestASecondCardThatBuysIsRefusedUnlessItRevisesTheFirst(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	}))
	buying := func(id string, perDay int) map[string]any {
		var c map[string]any
		if err := json.Unmarshal([]byte(`{"id":"`+id+`","subject":"agt_shop","domain":"gateway",`+
			`"grants":[{"action":"browse_pay_vqdf","opens":[{"class":"money"}],`+
			`"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"per_day":1500,"purchases_per_day":`+strconv.Itoa(perDay)+`,"categories":["stationery_stores_office_and_school_supply_stores"]}}],`+
			`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", buying("shop-buys", 3)); rr.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", rr.Code, rr.Body.String())
	}
	submit := func(cards ...any) (int, string) {
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_shop", "label": "Shop", "cards": cards})
		msg, _ := out["error"].(string)
		return code, msg
	}
	const two = "this agent would hold 2 Cards that buy (shop-buys-2, shop-buys): one Card buys for an agent, so change the one in force under its own id, never add a second"
	if code, msg := submit(buying("shop-buys-2", 6)); code != http.StatusConflict || msg != two {
		t.Fatalf("a second Card that buys: %d %s", code, msg)
	}
	// The one in force revised and a second added, in one draft: still two.
	if code, msg := submit(buying("shop-buys", 6), buying("shop-buys-2", 6)); code != http.StatusConflict ||
		msg != "this agent would hold 2 Cards that buy (shop-buys, shop-buys-2): one Card buys for an agent, so change the one in force under its own id, never add a second" {
		t.Fatalf("a revision and a second Card in one draft: %d %s", code, msg)
	}
	var reads map[string]any
	if err := json.Unmarshal([]byte(`{"id":"shop-reads","subject":"agt_shop","domain":"gateway","grants":[{"action":"browse_checkout_vqdf"}],`+
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`), &reads); err != nil {
		t.Fatal(err)
	}
	if code, msg := submit(reads); code != http.StatusCreated {
		t.Fatalf("a new Card that doesn't buy: %d %s", code, msg)
	}
	if code, msg := submit(buying("shop-buys", 6)); code != http.StatusCreated {
		t.Fatalf("the Card that buys, revised under its own id: %d %s", code, msg)
	}
	// Issued directly, the same: a second Card that buys beside the one in force is refused; reissuing it under its id isn't.
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", buying("shop-buys-direct", 6)); rr.Code != http.StatusConflict ||
		!strings.Contains(rr.Body.String(), "this agent already has a Card that buys (shop-buys): one Card buys for an agent, so change that one under its own id, or revoke it first, never add a second") {
		t.Fatalf("a second Card that buys, issued directly: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", buying("shop-buys", 6)); rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
		t.Fatalf("the Card that buys, reissued under its id: %d %s", rr.Code, rr.Body.String())
	}
	// An agent with no Card in force: two new Cards that buy in one draft are two too.
	other := func(id string) map[string]any {
		c := buying(id, 3)
		c["subject"] = "agt_new"
		return c
	}
	code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_new", "label": "New", "cards": []any{other("new-a"), other("new-b")}})
	if msg, _ := out["error"].(string); code != http.StatusConflict ||
		msg != "this agent would hold 2 Cards that buy (new-a, new-b): one Card buys for an agent, so change the one in force under its own id, never add a second" {
		t.Fatalf("two new Cards that buy in one draft: %d %s", code, msg)
	}
}

// The Card in force reads in KIFF's own words, as its draft did: the list of
// Cards carries each one's lines, its purchase rule included, so the owner
// and Coach see the rule they signed, never "10,000 calls a day" alone.
// Category: correctness
func TestACardInForceCarriesItsLinesWithItsPurchaseRule(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	}))
	var card map[string]any
	if err := json.Unmarshal([]byte(`{"id":"shop-buys","subject":"agt_shop","domain":"gateway",`+
		`"grants":[{"action":"browse_pay_vqdf","opens":[{"class":"money"}],`+
		`"purchase":{"mode":"ask_each_time","currency":"EUR","per_purchase":500,"per_day":1500,"purchases_per_day":3,"categories":["stationery_stores_office_and_school_supply_stores"],"ways":["card_on_page","shop_system"]}}],`+
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`), &card); err != nil {
		t.Fatal(err)
	}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card); rr.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", rr.Code, rr.Body.String())
	}
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var out struct {
		Mandates []struct {
			ID    string   `json:"id"`
			Lines []string `json:"lines"`
		} `json:"mandates"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, m := range out.Mandates {
		if m.ID != "shop-buys" {
			continue
		}
		joined := strings.Join(m.Lines, "\n")
		// The ways the owner allows, in their order, are on the lines they signed (a first Card's ways are never signed unseen).
		for _, want := range []string{"May move money", "Buys: asks you each time · pays only these ways, in this order: 1. a payment card made just for this order, on the shop's page; " +
			"2. a payment card made just for this order, through the shop's own system · up to €5 a purchase · up to €15 a day", "3 purchases a day", "only these kinds of shop: stationery shops"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("the Card in force doesn't say %q: %q", want, m.Lines)
			}
		}
		return
	}
	t.Fatalf("no shop-buys in %s", rr.Body.String())
}

// Invariant: a drafted browser pay with no purchase rule is refused only when it's new
// Category: money
// Attack: a pay Card issued directly with no rule (it never buys) could no longer be revised, restored or widened from a
// hold, since every one of those drafts its Cards again, and the owner would read words written for the drafter
// Refused: draftCards refuses a pay grant with no rule that the Card in force under that id doesn't already grant; one it
// carries goes through as it was issued
func TestAPayWithNoRuleIsRefusedOnlyWhenTheDraftAddsIt(t *testing.T) {
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML})
	direct := map[string]any{"id": "shop-direct", "subject": "agt_shop", "domain": "gateway",
		"grants":     []any{map[string]any{"action": "browse_checkout_vqdf"}, map[string]any{"action": "browse_pay_vqdf", "opens": []any{map[string]any{"class": "money"}}}},
		"aggregates": []any{map[string]any{"quantity": "count", "limit": 20, "window": "calendar_day"}}}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", direct); rr.Code != http.StatusCreated {
		t.Fatalf("a pay Card issued directly: %d %s", rr.Code, rr.Body.String())
	}
	submit := func(card string) (int, string) {
		var c any
		if err := json.Unmarshal([]byte(card), &c); err != nil {
			t.Fatal(err)
		}
		code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "agt_shop", "label": "Shop", "cards": []any{c}})
		msg, _ := out["error"].(string)
		return code, msg
	}
	// Its revision keeps the pay as it was issued: carried, not refused.
	revised := `{"id":"shop-direct","subject":"agt_shop","domain":"gateway","grants":[{"action":"browse_checkout_vqdf"},{"action":"browse_pay_vqdf","opens":[{"class":"money"}]}],` +
		`"aggregates":[{"quantity":"count","limit":30,"window":"calendar_day"}]}`
	if code, msg := submit(revised); code != http.StatusCreated {
		t.Fatalf("the directly issued pay Card's revision: %d %s", code, msg)
	}
	// A Card no longer in force carries nothing: revoked, its pay with no rule is new again in a draft under its id.
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/shop-direct/revoke", nil); rr.Code != http.StatusOK {
		t.Fatalf("revoke the directly issued Card: %d %s", rr.Code, rr.Body.String())
	}
	if code, msg := submit(revised); code == http.StatusCreated || !strings.Contains(msg, "pays a checkout, so its grant carries a purchase rule") {
		t.Errorf("a revoked Card's pay carried: %d %s", code, msg)
	}
	// A pay with no rule on another Card is new in the draft: refused, in any case.
	for _, action := range []string{"browse_pay_vqdf", "BROWSE_PAY_VQDF"} {
		added := `{"id":"shop-new","subject":"agt_shop","domain":"gateway","grants":[{"action":"` + action + `","opens":[{"class":"money"}]}],` +
			`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
		if code, msg := submit(added); code != http.StatusBadRequest || !strings.Contains(msg, "pays a checkout, so its grant carries a purchase rule") {
			t.Errorf("a new pay with no rule (%s): %d %s", action, code, msg)
		}
	}
	// Only the same action is carried: a Card in force under the id with another no-rule grant (the checkout) and no pay
	// carries nothing, so a draft of that id adding the pay with no rule adds it, and is refused.
	checkout := map[string]any{"id": "shop-checkout", "subject": "agt_shop", "domain": "gateway",
		"grants":     []any{map[string]any{"action": "browse_checkout_vqdf"}},
		"aggregates": []any{map[string]any{"quantity": "count", "limit": 20, "window": "calendar_day"}}}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", checkout); rr.Code != http.StatusCreated {
		t.Fatalf("a checkout Card issued directly: %d %s", rr.Code, rr.Body.String())
	}
	addsPay := `{"id":"shop-checkout","subject":"agt_shop","domain":"gateway","grants":[{"action":"browse_checkout_vqdf"},{"action":"browse_pay_vqdf","opens":[{"class":"money"}]}],` +
		`"aggregates":[{"quantity":"count","limit":20,"window":"calendar_day"}]}`
	if code, msg := submit(addsPay); code != http.StatusBadRequest || !strings.Contains(msg, "pays a checkout, so its grant carries a purchase rule") {
		t.Errorf("a pay added beside a carried checkout: %d %s", code, msg)
	}
}
