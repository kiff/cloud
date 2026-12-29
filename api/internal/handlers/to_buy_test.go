package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// buysBy reads the kinds and the purchases of its Cards, as the store's authorizer does.
type buysBy struct {
	MandateAuthorizer
	cards []mandate.Mandate
	at    time.Time
	err   error
}

func (b buysBy) KindClass(_ context.Context, _ string, req mandate.Request) (string, error) {
	return mandate.KindClass(b.cards, req, b.at), nil
}

func (b buysBy) ToBuy(_ context.Context, _ string, req mandate.Request, texts []string, says bool, at string) (goes, held bool, err error) {
	goes, held = mandate.ToBuy(b.cards, req, texts, says, at, b.at)
	return b.err == nil && goes, b.err == nil && held, b.err
}

// Invariant: under a Card that buys by itself, what a purchase needs on the shop's pages goes, and everything else there asks its
// person: never refused, and never let by
// Category: authority, what leaves
// Attack: a newsletter, a message, a sign-up under "buy up to 30 euros by yourself"; the same clicks where each purchase asks;
// a caller outside KIFF's gateway that says it's to buy; Cards nobody can read
// Refused: each waits for its person
func TestTheClicksOfAPurchaseGoAndTheRestAsks(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	card := func(mode string, alone int64) mandate.Mandate {
		return mandate.Mandate{ID: "c1", Subject: "shop", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Aggregates: []mandate.Aggregate{mandate.KIFFGuard()},
			Grants: []mandate.Grant{{Action: "browse_pay_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: &mandate.PurchaseRule{Mode: mode, Currency: "EUR", AloneUpTo: alone, PerWeek: 10000,
				Categories: []string{"stationery"}, Shops: []string{"shop.example"}, DeliverTo: &mandate.DeliveryAddress{Line1: "1 rue de l'Exemple", PostalCode: "75001", City: "Paris", Country: "FR"}}},
				{Action: "browse_act_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}}
	}
	alone, each := card(mandate.PurchaseAsksAbove, 3000), card(mandate.PurchaseAskEachTime, 0)
	counted := card(mandate.PurchaseWithinLimits, 0)
	counted.Grants[0].Purchase.PerWeek, counted.Grants[0].Purchase.PerPurchase, counted.Grants[0].Purchase.PerDayCount = 0, 3000, 3
	plainCard := card(mandate.PurchaseAsksAbove, 3000)
	plainCard.Grants = plainCard.Grants[1:]
	const goes, asks = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired
	for name, c := range map[string]struct {
		card  mandate.Mandate
		toBuy any
		err   error
		at    string // where, for one that types something; shop.example where it says none
		says  bool   // it also sends numbers that its form's mark alone says
		out   bool   // not from KIFF's gateway
		plain bool   // it sends nothing: a write by its steps
		ask   string // the tool's own ask, and why
		why   string
		want  mandate.Outcome
	}{
		"in the cart": {card: alone, toBuy: []any{}, want: goes},
		"in the cart, one of them by the shop's button":     {card: alone, toBuy: []any{}, says: true, want: goes},
		"the same with no total on the Card":                {card: counted, toBuy: []any{}, says: true, want: asks},
		"in the cart, with no total on the Card":            {card: counted, toBuy: []any{}, want: goes},
		"the shop's button and a message":                   {card: alone, toBuy: []any{"Where is my order?"}, says: true, want: asks},
		"the shop's button where each purchase asks":        {card: each, toBuy: []any{}, says: true, want: asks},
		"the shop's button on Cards nobody can read":        {card: alone, toBuy: []any{}, says: true, err: errors.New("no database"), want: asks},
		"the shop's button, said by somebody else":          {card: alone, toBuy: []any{}, says: true, out: true},
		"the shop's button, in a word KIFF can't read":      {card: alone, toBuy: "yes", says: true, want: asks},
		"the address they signed":                           {card: alone, toBuy: []any{"1 rue de l'Exemple", "75001"}, want: goes},
		"the address they signed, at another site":          {card: alone, toBuy: []any{"1 rue de l'Exemple", "75001"}, at: "other.example", want: asks},
		"their address, left in its fields at another site": {card: alone, toBuy: []any{"75001"}, at: "other.example", plain: true, want: asks},
		"the form that holds it":                            {card: alone, toBuy: []any{}, at: "shop.example", want: goes},
		"the form that holds it, at another site":           {card: alone, toBuy: []any{}, at: "other.example", want: asks},
		"a newsletter": {card: alone, toBuy: []any{"a@b.example"}, want: asks},
		"a message left in a field, in the job's own words": {card: alone, toBuy: []any{"Where is my order?"}, plain: true, want: asks},
		"the same on a Card that doesn't buy":               {card: plainCard, toBuy: []any{"Where is my order?"}, plain: true, want: goes},
		"their address, left in its fields":                 {card: alone, toBuy: []any{"75001"}, plain: true, want: goes},
		"a message":                                         {card: alone, toBuy: []any{"Where is my order?"}, want: asks},
		"a form the gateway couldn't vouch for":             {card: alone, want: asks},
		"a word KIFF can't read":                            {card: alone, toBuy: "yes", want: asks},
		"where each purchase asks":                          {card: each, toBuy: []any{}, want: asks},
		"Cards nobody can read":                             {card: alone, toBuy: []any{}, err: errors.New("no database"), want: asks},
		"said by somebody else":                             {card: alone, toBuy: []any{}, out: true},
		"their address, out of their records":               {card: alone, toBuy: []any{"1 rue de l'Exemple"}, ask: words.OwnerAskEachCall, why: eachCallWhyRecords, want: goes},
		"how many, out of their records":                    {card: alone, toBuy: []any{}, ask: words.OwnerAskEachCall, why: eachCallWhyRecords, want: goes},
		"another street, out of their records":              {card: alone, toBuy: []any{"1 rue de l'Exemple", "2 rue"}, ask: words.OwnerAskEachCall, why: eachCallWhyRecords, want: asks},
		"their address where each purchase asks":            {card: each, toBuy: []any{"75001"}, ask: words.OwnerAskEachCall, why: eachCallWhyRecords, want: asks},
		"their address, and another ask of the tool's":      {card: alone, toBuy: []any{"75001"}, ask: words.OwnerAskEachCall, why: eachCallWhyHandsOut, want: asks},
		"their address, and an ask of its run's":            {card: alone, toBuy: []any{"75001"}, ask: words.OwnerAskRunRecord, why: eachCallWhyRecords, want: asks},
	} {
		params := map[string]any{GatewayClassParam: "irreversible", GatewayClassByParam: "unknown", GatewayReachesUnboundParam: true}
		if c.plain {
			params = map[string]any{GatewayClassParam: "write"}
		}
		if c.toBuy != nil && c.says {
			params[GatewayToBuySaysParam] = c.toBuy
		} else if c.toBuy != nil {
			params[GatewayToBuyParam] = c.toBuy
		}
		if texts, _ := c.toBuy.([]any); c.at != "" || len(texts) > 0 {
			params[GatewayToBuyAtParam] = cmp.Or(c.at, "shop.example")
		}
		if c.why != "" {
			params[GatewayEachCallWhyParam] = c.why
		}
		ctx := context.Background()
		if !c.out {
			ctx = withGatewaySigned(ctx)
		}
		class, left := takeClass(ctx, domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "browse_act_k3x9", Parameters: params})
		if len(left.Parameters) != 0 {
			t.Errorf("%s: kept with the call: %v", name, left.Parameters)
		}
		if c.out {
			if class.toBuy {
				t.Errorf("%s: taken from a caller KIFF didn't sign for", name)
			}
			continue
		}
		h := &ProposalsHandler{mandates: buysBy{cards: []mandate.Mandate{c.card}, at: now, err: c.err}}
		req := mandate.Request{Subject: "shop", Domain: gatewayDomain, Action: "browse_act_k3x9", OwnerAsk: c.ask}
		ctx = withCoveringSlot(ctx)
		h.classInto(withClass(ctx, class), "t1", &req)
		// The permit says so where the Card that buys let it go, and nowhere it asks but for another ask of the tool's own, whose
		// approval the permit names in its place. A step that sends and types nothing is nobody's to say.
		if to := coveringOf(ctx).toBuy; to != (c.toBuy != nil && c.want == goes && c.card.FillsToBuy("browse_act_k3x9")) && c.ask == "" {
			t.Errorf("%s: a purchase's: %v", name, to)
		}
		d, err := mandate.Trial([]mandate.Mandate{c.card}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
		if err != nil || d.Outcome != c.want {
			t.Errorf("%s: %s (%s) %v, want %s", name, d.Outcome, d.Reason, err, c.want)
		}
	}
}

// The purchase's line says what goes by itself on the shop's pages and what still asks, in every language whole; one that asks
// each time says nothing of it.
func TestAPurchaseSaysWhatItDoesOnTheShopsPages(t *testing.T) {
	p := cardwords.Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 10000, FillsIn: true, Categories: []string{"stationery_stores_office_and_school_supply_stores"}}
	line, err := cardwords.PurchaseLine(p, words.Of(words.EN))
	const says = "Buys up to €30.00 a purchase without asking you · to buy, it fills in and clicks on the shop's pages by itself · if a shop's form wants your details, it asks you first · "
	if err != nil || !strings.HasPrefix(line, says) && !strings.HasPrefix(line, strings.Replace(says, "€30.00", "€30", 1)) {
		t.Errorf("%q %v", line, err)
	}
	p.FillsIn = false
	if line, _ := cardwords.PurchaseLine(p, words.Of(words.EN)); strings.Contains(line, "fills in") {
		t.Errorf("without the pages: %q", line)
	}
	p.Mode, p.AloneUpTo, p.FillsIn = mandate.PurchaseAskEachTime, 0, true
	if line, _ := cardwords.PurchaseLine(p, words.Of(words.EN)); strings.Contains(line, "fills in") {
		t.Errorf("one that asks each time: %q", line)
	}
}

// The draft a person reads and signs, whole: one Card with the pay and its page tool, lines that say what goes and what asks, and
// what KIFF answers that each tool holds, which whoever takes the yes compares with the rules: the page tool runs, with no
// figure of the purchase's on it.
func TestADraftThatBuysHoldsItsPagesAsAgreed(t *testing.T) {
	pages := browserPayYAML[strings.Index(browserPayYAML, "  - name: browse_checkout_vqdf"):strings.Index(browserPayYAML, "  - name: browse_pay_vqdf")]
	r := newDraftRigOn(t, gatewayDomainSource{stubDomainSource{yaml: strings.Replace(browserPayYAML, pages, pages+strings.ReplaceAll(pages, "browse_checkout", "browse_act"), 1)}},
		WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
			return purchase.Availability{Available: true, Country: "FR"}, nil
		}),
		WithMandatesCardPays(func(tenant, currency string) bool { return tenant == admin().Tenant && currency == "EUR" }),
		WithMandatesToolTitles(classedTools{"browse_pay_vqdf": tooloutcome.ToolClass{Class: mandate.ClassMoney, Known: true, HandsOutRead: true},
			"browse_act_vqdf": tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}}))
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = append(coach.Roles, auth.RoleSetupReader)
	money := func(most int, window string) map[string]any {
		return map[string]any{"of": "sum(total)", "most": most, "currency": "EUR", "window": window, "past": "asks"}
	}
	send := func(id auth.Identity, path string, body map[string]any) map[string]any {
		t.Helper()
		rr := do(t, r.mux, id, http.MethodPost, path, body)
		var d map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &d); err != nil || rr.Code/100 != 2 {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		return d
	}
	d := send(coach, "/v1/me/agent-drafts", map[string]any{"agent_id": "shop", "label": "Shop",
		"actions": []any{map[string]any{"tool": "buy", "action": "browse_pay_vqdf"}, map[string]any{"tool": "pages", "action": "browse_act_vqdf"}},
		"rules": []any{map[string]any{"tool": "pages", "each_call": "runs"},
			map[string]any{"tool": "buy", "each_call": "runs", "limits": []any{money(3000, "each"), money(10000, "rolling_7d")},
				"purchase": map[string]any{"currency": "EUR", "ways": []any{"card_on_page"}, "categories": []any{"stationery_stores_office_and_school_supply_stores"}}}}})
	if asks := mustJSON(t, d["asks_anyway"]); strings.Contains(asks, "browse_act") || strings.Contains(asks, "pages") {
		t.Errorf("said to ask anyway: %s", asks)
	}
	d = send(admin(), "/v1/me/agent-drafts/"+d["id"].(string)+"/complete", map[string]any{"version": d["version"], "suggested": []any{},
		"deliver_to": map[string]any{"line1": "14 Rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}})
	if n := len(jsonObjects(d["cards"])); n != 1 {
		t.Fatalf("%d Cards: %s", n, mustJSON(t, d["cards"]))
	}
	held := map[string]map[string]any{}
	for _, h := range jsonObjects(d["holds"]) {
		held[h["action"].(string)] = h
	}
	page, pay := held["browse_act_vqdf"], held["browse_pay_vqdf"]
	if page == nil || page["each_call"] != "runs" || len(jsonObjects(page["limits"])) != 0 || page["purchase"] != nil {
		t.Errorf("the page tool holds %s", mustJSON(t, page))
	}
	if pay == nil || pay["each_call"] != "runs" || len(jsonObjects(pay["limits"])) != 2 || pay["purchase"] == nil {
		t.Errorf("the pay holds %s", mustJSON(t, pay))
	}
	drawn := mustJSON(t, d["category_lines"])
	if !strings.Contains(drawn, "it fills in and clicks on the shop's pages by itself · if a shop's form wants your details, it asks you first") {
		t.Errorf("the lines: %s", drawn)
	}
	// The purchase's line has its terms beside it, for an app to lay out: exactly the line, term by term.
	var beside int
	for _, l := range jsonObjects(d["category_lines"]) {
		terms, said := jsonObjects(l["terms"]), []string{}
		if len(terms) == 0 {
			continue
		}
		beside++
		for _, term := range terms {
			said = append(said, term["words"].(string))
			if term["folded"] == true && term["kind"] != "fills_in" {
				t.Errorf("folded: %v", term)
			}
		}
		if strings.Join(said, " · ") != l["words"] || !slices.Contains(said, "delivers only to: 14 Rue des Lilas, 69003 Lyon, FR") || l["group"] != "goes_ahead" {
			t.Errorf("the line %v and its terms %v", l["words"], said)
		}
	}
	if beside != 1 {
		t.Errorf("%d lines with terms of their own: %s", beside, drawn)
	}
	if !strings.Contains(drawn, "If it can't tell what a step would do, it asks you first.") {
		t.Errorf("a step it can't tell, by the lines: %s", drawn)
	}
	for _, untrue := range []string{"Coach's suggestion", "it doesn't do it", "each call asks", "Each call asks"} {
		if strings.Contains(drawn, untrue) {
			t.Errorf("a line says %q: %s", untrue, drawn)
		}
	}
	rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+d["id"].(string)+"/confirm", map[string]any{"version": d["version"]})
	if rr.Code != http.StatusOK {
		t.Fatalf("the yes: %d %s", rr.Code, rr.Body)
	}
}
