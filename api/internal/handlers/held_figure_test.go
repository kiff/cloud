package handlers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a sum on a held card is money in its currency, or says that nobody said the currency, and never a bare number
// Category: disclosure
// Attack: a caller outside the gateway names another currency; the gateway's word is of an argument the call hasn't got
// Refused: nothing is said by it, and the sum is always the one in the call that its person is asked about
func TestAHeldFigureSaysItsCurrency(t *testing.T) {
	args := json.RawMessage(`{"customer":"cus_1","amount":9500,"description":"Boiler repair"}`)
	rest := []string{"customer: cus_1", "description: Boiler repair"}
	bare := []string{"amount: 9500", "customer: cus_1", "description: Boiler repair"}
	said := func(arg, currency, places any) map[string]any {
		return map[string]any{GatewayFigureArgParam: arg, GatewayFigureCurrencyParam: currency, GatewayFigurePlacesParam: places}
	}
	for name, c := range map[string]struct {
		params   map[string]any
		unsigned bool
		lang     string
		text     string
		details  []string
	}{
		"in euros":                          {params: said("amount", "EUR", nil), text: "€95", details: rest},
		"in euros, in German":               {params: said("amount", "EUR", nil), lang: "de", text: "95\u00a0€", details: rest},
		"in yen, which has no smaller unit": {params: said("amount", "JPY", nil), text: "¥9,500", details: rest},
		"in krónur, as its vendor counts":   {params: said("amount", "ISK", "2"), text: "ISK 95", details: rest},
		"no currency said":                  {params: said("amount", "", nil), text: "9,500 (no currency)", details: rest},
		"a currency that isn't one":         {params: said("amount", "ZZZ", nil), text: "9,500 (no currency)", details: rest},
		"places that aren't any":            {params: said("amount", "EUR", "x"), text: "9,500 (no currency)", details: rest},
		"of an argument it hasn't got":      {params: said("total", "EUR", nil), details: bare},
		"of one that isn't a number":        {params: said("customer", "EUR", nil), details: bare},
		"said by a caller KIFF can't vouch": {params: said("amount", "EUR", nil), unsigned: true, details: bare},
		"nothing said":                      {params: map[string]any{}, details: bare},
	} {
		ctx := context.Background()
		if !c.unsigned {
			ctx = withGatewaySigned(ctx)
		}
		class, left := takeClass(ctx, domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "line_a1b2", Parameters: c.params})
		if len(left.Parameters) != 0 {
			t.Errorf("%s: kept with the call: %v", name, left.Parameters)
		}
		// The call as it's decided on, so what's held is what the gateway said.
		req := (&ProposalsHandler{}).mandateRequest(withClass(ctx, class), auth.Identity{Tenant: "t1", AgentID: "agt_1"}, left, domain.Spec{Domain: gatewayDomain}, "")
		if len(req.Parameters)+len(req.Resources)+len(req.Uncountable) != 0 {
			t.Errorf("%s: the figure takes part in the decision: %+v", name, req)
		}
		e := mandate.Exception{Request: req}
		lang := c.lang
		if lang == "" {
			lang = "en"
		}
		v := withHeldWords(map[string]any{"arguments": args}, e, "https://app.example", wordsIn(lang))
		text, _ := v["amount_text"].(string)
		if text != c.text {
			t.Errorf("%s: %q, want %q", name, text, c.text)
		}
		if got, _ := v["details"].([]string); !slices.Equal(got, c.details) {
			t.Errorf("%s: details %q, want %q", name, got, c.details)
		}
	}
}

// Invariant: a hold with a sum in a currency never says beside it that KIFF can't tell whether money is in it, on its line or its breach's
// Category: disclosure
func TestAHeldFiguresBreachSaysTheSame(t *testing.T) {
	r := httptest.NewRequest("GET", "/v1/me/card-exceptions", nil)
	w := wordsIn("en")
	for name, c := range map[string]struct {
		currency string
		want     string
	}{
		"in euros":         {"EUR", w.OwnerAskText(words.OwnerAskEachCall, nil)},
		"no currency said": {"", ownerAskLine(words.OwnerAskUnknownMoney)},
	} {
		e := mandate.Exception{Request: mandate.Request{Action: "line_a1b2", Domain: gatewayDomain, OwnerAsk: words.OwnerAskUnknownMoney, FigureArg: "amount", FigureCurrency: c.currency},
			Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
		b := askBreach(words.OwnerAskUnknownMoney)
		v := NewMandatesHandler(mandate.NewMemoryStore(), unitDomains{}).amountUnits(r, "t1").annotate(
			map[string]any{"arguments": json.RawMessage(`{"amount":9500}`), "breaches": []map[string]any{b}}, e)
		got := v["breaches"].([]map[string]any)[0]["reason"]
		if got != c.want {
			t.Errorf("%s: the breach says %q, want %q", name, got, c.want)
		}
		v = withHeldWords(v, e, "https://app.example", w)
		if known := v["reason_text"] == w.EachCallAsks; known != (c.currency != "") {
			t.Errorf("%s: the hold says %q", name, v["reason_text"])
		}
	}
}
