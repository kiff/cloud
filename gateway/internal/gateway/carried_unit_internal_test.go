package gateway

import (
	"encoding/json"
	"slices"
	"testing"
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

// Invariant: KIFF is told the currency a call's amount is in only as its connection names it
// Category: money
// Attack: an amount decided as euros on a tool whose connection never said its currency
// Refused: no currency goes with such a call
func TestTheCurrencyGoesWithTheCallOnlyWhenKnown(t *testing.T) {
	for unit, want := range map[string]any{"EUR": "EUR", "": nil} {
		p, err := Tool{Name: "pay", AmountArg: "amount", AmountUnit: unit, InputSchema: json.RawMessage(`{"type":"object"}`)}.params(map[string]any{"amount": json.Number("2000")})
		if err != nil || p[AmountCurrencyParam] != want {
			t.Errorf("a connection that names %q: %v %v, want %v", unit, p[AmountCurrencyParam], err, want)
		}
	}
}
