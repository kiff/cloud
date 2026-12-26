package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/gateway/internal/thune"
)

// Invariant: an amount is counted only in its Card's own currency: a call that names another is never decided on the Card
// Category: authority
// Attack: a taf with €200 a week pays 200 dollars, or 200 yen, by naming the currency on the call, beside a nested
// amount, in the connection's own fixed arguments, or as something that isn't text
// Refused: each, before KIFF decides it, with both currencies named; a call in the Card's currency, or that names none, goes on
func TestAPaymentInAnotherCurrencyIsNeverCountedInTheCards(t *testing.T) {
	pay := Tool{Name: "pay", AmountArg: "amount", AmountUnit: "EUR", AmountScale: 2}
	nested := pay
	nested.AmountPath = "amount.value"
	fixed := pay
	fixed.FixedArgs = json.RawMessage(`{"currency":"usd"}`)
	unitless := pay
	unitless.AmountUnit = ""
	noAmount := pay
	noAmount.AmountArg = ""
	for name, row := range map[string]struct {
		tool Tool
		args string
		unit string // the currency refused, or "" where the call goes on
	}{
		"dollars on the call":                {pay, `{"amount":2000,"currency":"usd"}`, "USD"},
		"yen, as currencyCode":               {pay, `{"amount":2000,"currencyCode":"JPY"}`, "JPY"},
		"dollars beside a nested amount":     {nested, `{"amount":{"value":2000,"currency_code":"USD"}}`, "USD"},
		"dollars on the call, amount nested": {nested, `{"amount":{"value":2000},"currency":"USD"}`, "USD"},
		"dollars in the connection's own":    {fixed, `{"amount":2000}`, "USD"},

		"euros":                            {pay, `{"amount":2000,"currency":"eur"}`, ""},
		"no currency named":                {pay, `{"amount":2000,"note":"currency: usd"}`, ""},
		"a tool whose Card counts no unit": {unitless, `{"amount":2000,"currency":"usd"}`, ""},
		"a tool that carries no amount":    {noAmount, `{"currency":"usd"}`, ""},
	} {
		reasons, msg, unit := (&agent{}).checkUnit(t.Context(), row.tool, nil, json.RawMessage(row.args))
		if row.unit == "" {
			if len(reasons) != 0 {
				t.Errorf("%s: refused %v %q", name, reasons, msg)
			}
			continue
		}
		if !slices.Equal(reasons, []string{ReasonUnitMismatch}) || unit != row.unit {
			t.Errorf("%s: %v in %q, want refused in %s", name, reasons, unit, row.unit)
		}
	}
	if reasons, _, _ := (&agent{}).checkUnit(t.Context(), pay, nil, json.RawMessage(`{"amount":2000,"currency":{"code":"usd"}}`)); !slices.Equal(reasons, []string{ReasonUnitMismatch}) {
		t.Errorf("a currency that isn't text: %v, want refused", reasons)
	}
}

// Invariant: KIFF is told a call's currency only when this call's is known, and a tool reads as always saying it only when
// every call does
// Category: money
// Attack: a connection somebody set to euros, on an app that charges dollars: the tool takes no currency, the taf leaves it
// off, though the app's schema requires it, or it names euros in an argument the app never reads, and dollars are counted
// against "€200 a week"
// Refused: no currency goes with such a call, so a total alone lets none run; and before it's signed, the tool isn't one
// whose calls always say it
func TestACurrencyIsKnownOnlyFromTheCall(t *testing.T) {
	schema := func(s string) json.RawMessage { return json.RawMessage(`{"type":"object",` + s + `}`) }
	const amount = `"amount":{"type":"integer"}`
	none := Tool{Name: "pay", AmountArg: "amount", AmountUnit: "EUR", InputSchema: schema(`"properties":{` + amount + `}`)}
	with := func(change func(*Tool)) Tool { t := none; change(&t); return t }
	optional := with(func(t *Tool) { t.InputSchema = schema(`"properties":{` + amount + `,"currency":{"type":"string"}}`) })
	required := with(func(t *Tool) {
		t.InputSchema = schema(`"properties":{` + amount + `,"currency":{"type":"string"}},"required":["amount","currency"]`)
	})
	nested := with(func(t *Tool) {
		t.AmountPath = "total.value"
		t.InputSchema = schema(`"properties":{"total":{"type":"object","properties":{"value":{},"currency_code":{}},"required":["value","currency_code"]}}`)
	})
	fixedTo := func(t Tool, args string) Tool { t.FixedArgs = json.RawMessage(args); return t }
	for name, c := range map[string]struct {
		tool        Tool
		args        string
		call, every bool
	}{
		"the tool takes no currency":                     {none, `{"amount":2000}`, false, false},
		"it takes none, and the call names one":          {none, `{"amount":2000,"currency":"EUR"}`, false, false},
		"it can, and the call doesn't":                   {optional, `{"amount":2000}`, false, false},
		"it can, and the call does":                      {optional, `{"amount":2000,"currency":"eur"}`, true, false},
		"it must, and the call does":                     {required, `{"amount":2000,"currency":"eur"}`, true, true},
		"beside a nested amount":                         {nested, `{"total":{"value":2000,"currency_code":"EUR"}}`, true, true},
		"it must, and the call leaves it off":            {required, `{"amount":2000}`, false, true},
		"beside a nested amount, left off":               {nested, `{"total":{"value":2000}}`, false, true},
		"the connection sends one the tool takes":        {fixedTo(optional, `{"currency":"eur"}`), `{"amount":2000}`, true, true},
		"the connection sends one the tool doesn't take": {fixedTo(none, `{"currency":"eur"}`), `{"amount":2000}`, false, false},
		"a lookup reads it":                              {with(func(t *Tool) { t.UnitLookup = &UnitLookup{Tool: "get", Argument: "id", Path: "currency"} }), `{"amount":2000}`, true, true},
		"the connection names no currency":               {with(func(t *Tool) { t.InputSchema, t.AmountUnit = required.InputSchema, "" }), `{"amount":2000,"currency":"eur"}`, false, false},
	} {
		if got := c.tool.saysCurrency(json.RawMessage(c.args)); got != c.call {
			t.Errorf("%s: this call's known %v, want %v", name, got, c.call)
		}
		if got := c.tool.EveryCallSaysCurrency(); got != c.every || c.tool.ClassRecord().UnitSaid != c.every {
			t.Errorf("%s: every call's known %v, want %v", name, got, c.every)
		}
		// Said by every call only because KIFF sends back one that doesn't.
		if missing := c.tool.missingCurrency(json.RawMessage(c.args)); (missing != "") != (c.every && !c.call) {
			t.Errorf("%s: sent back for %q", name, missing)
		}
	}
	// A refund with a reviewed case: its charge's currency is read, and any other refused, before it's decided. A look has none.
	refund := with(func(t *Tool) { t.Case = &CaseProfile{} })
	look := with(func(t *Tool) { t.Case, t.ReadOnly = &CaseProfile{}, true })
	unnamed := with(func(t *Tool) { t.Case, t.AmountUnit = &CaseProfile{}, "" })
	governed, plain := &agent{g: &Gateway{Thune: &thune.Store{}}}, &agent{g: &Gateway{}}
	for name, c := range map[string]struct {
		a           *agent
		tool        Tool
		call, every bool
	}{
		"a refund's case":                    {governed, refund, true, true},
		"one whose case nothing reads":       {plain, refund, false, true},
		"no case":                            {governed, none, false, false},
		"a look":                             {governed, look, false, false},
		"a refund that counts no currency":   {governed, unnamed, false, false},
		"no case, and the call says it does": {plain, optional, true, false},
	} {
		if got := c.a.knowsCurrency(c.tool, json.RawMessage(`{"amount":2000,"currency":"eur"}`)); got != c.call {
			t.Errorf("%s: this call's known %v, want %v", name, got, c.call)
		}
		if got := c.tool.ClassRecord().UnitSaid; got != c.every {
			t.Errorf("%s: every call's known %v, want %v", name, got, c.every)
		}
	}
	if reasons, _, unit := (&agent{}).checkUnit(t.Context(), fixedTo(optional, `{"currency":"eur"}`), nil, json.RawMessage(`{"amount":2000,"currency_code":"USD"}`)); !slices.Equal(reasons, []string{ReasonUnitMismatch}) || unit != "USD" {
		t.Errorf("the connection's euros beside the call's dollars: %v in %q, want refused in USD", reasons, unit)
	}
	// Two names for it that disagree: refused, whichever is read first.
	for range 20 {
		if reasons, _, unit := (&agent{}).checkUnit(t.Context(), none, nil, json.RawMessage(`{"amount":2000,"currency":"eur","currency_code":"usd"}`)); !slices.Equal(reasons, []string{ReasonUnitMismatch}) || unit != "USD" {
			t.Fatalf("euros and dollars on one call: %v in %q, want refused in USD", reasons, unit)
		}
	}
}
