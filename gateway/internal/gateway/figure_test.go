package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a call that carries a sum no Card counts tells KIFF which argument it is and its currency, by where the call goes
// Category: disclosure
// Attack: the operation is another, or the taf's to set; the call names a currency beside the one its connection fixes; the sum isn't a whole number
// Refused: nothing is said of a call the row isn't of, and what's fixed is what's said
func TestAnInvoicesLineSaysItsFigure(t *testing.T) {
	says := func(op string) *VendorCall {
		return &VendorCall{Address: "mcp.stripe.com", Tool: "stripe_api_write", Operation: op}
	}
	line := Tool{Name: "line_a1b2", VendorTool: "stripe_api_write", App: "stripe", Mode: ModeRelay, Calls: says("PostInvoiceitems"),
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"customer":{"type":"string"},"amount":{"type":"integer"},"description":{"type":"string"}}}`),
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"PostInvoiceitems","currency":"eur"}`)}
	onKey := line
	onKey.VendorTool, onKey.App, onKey.Calls, onKey.FixedArgs = "PostInvoiceitems", "", &VendorCall{Method: "POST", Address: "api.stripe.com/v1/invoiceitems"}, json.RawMessage(`{"currency":"chf"}`)
	with := func(t Tool, change func(*Tool)) Tool { change(&t); return t }
	fix := func(args string) func(*Tool) { return func(t *Tool) { t.FixedArgs = json.RawMessage(args) } }
	for name, c := range map[string]struct {
		tool Tool
		args string
		want string // the argument, its currency and its places
	}{
		"signed in, its currency fixed":      {line, `{"customer":"cus_1","amount":9500}`, "amount EUR "},
		"on a key, its currency fixed":       {onKey, `{"amount":9500}`, "amount CHF "},
		"in a currency its vendor counts":    {with(line, fix(`{"stripe_api_operation_id":"PostInvoiceitems","currency":"isk"}`)), `{"amount":950000}`, "amount ISK 2"},
		"its currency left to the call":      {with(line, fix(`{"stripe_api_operation_id":"PostInvoiceitems"}`)), `{"amount":9500,"currency":"usd"}`, "amount USD "},
		"no currency said":                   {with(line, fix(`{"stripe_api_operation_id":"PostInvoiceitems"}`)), `{"amount":9500}`, "amount  "},
		"a credit":                           {line, `{"amount":-500}`, "amount EUR "},
		"another currency beside the fixed":  {line, `{"amount":9500,"currency":"usd"}`, "amount EUR "},
		"no sum":                             {line, `{"customer":"cus_1"}`, ""},
		"a sum that isn't a whole number":    {line, `{"amount":95.5}`, ""},
		"a sum as text":                      {line, `{"amount":"9500"}`, ""},
		"another operation is fixed":         {with(line, fix(`{"stripe_api_operation_id":"PostInvoices","currency":"eur"}`)), `{"amount":9500}`, ""},
		"no operation is fixed":              {with(line, fix(`{"currency":"eur"}`)), `{"amount":9500}`, ""},
		"another tool of that server's":      {with(line, func(t *Tool) { t.VendorTool = "create_invoice_item" }), `{"amount":9500}`, ""},
		"goes elsewhere":                     {with(onKey, func(t *Tool) { t.Calls = &VendorCall{Method: "POST", Address: "api.stripe.com/v1/coupons"} }), `{"amount":9500}`, ""},
		"says nothing of where it goes":      {with(line, func(t *Tool) { t.Calls = nil }), `{"amount":9500}`, ""},
		"its amount declared, which says it": {with(line, func(t *Tool) { t.AmountArg = "amount" }), `{"amount":9500}`, ""},
	} {
		var args map[string]any
		d := json.NewDecoder(strings.NewReader(c.args))
		d.UseNumber()
		if err := d.Decode(&args); err != nil {
			t.Fatal(err)
		}
		params, err := c.tool.params(args)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := ""
		if arg, said := params[contract.ParamFigureArg].(string); said {
			places, _ := params[contract.ParamFigurePlaces].(string)
			got = arg + " " + params[contract.ParamFigureCurrency].(string) + " " + places
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A row with no amount, one twice, or with places that aren't any stops the gateway's start, as any faulty row does.
func TestAFaultyFigureIsSaid(t *testing.T) {
	good := figureRow{VendorCall: VendorCall{Method: "POST", Address: "api.example.com/v1/lines"}, Amount: "amount", Currency: "currency", Why: "its reference"}
	with := func(change func(*figureRow)) figureRow { r := good; change(&r); return r }
	kept := figures
	defer func() { figures = kept }()
	for name, c := range map[string]struct {
		rows []figureRow
		ok   bool
	}{
		"good":           {[]figureRow{good}, true},
		"twice":          {[]figureRow{good, good}, false},
		"no amount":      {[]figureRow{with(func(r *figureRow) { r.Amount = "" })}, false},
		"one for both":   {[]figureRow{with(func(r *figureRow) { r.Currency = "amount" })}, false},
		"no why":         {[]figureRow{with(func(r *figureRow) { r.Why = " " })}, false},
		"places not any": {[]figureRow{with(func(r *figureRow) { r.Places = map[string]string{"ISK": "x"} })}, false},
		"goes nowhere":   {[]figureRow{with(func(r *figureRow) { r.Address = "" })}, false},
	} {
		figures = map[string]figureRow{}
		if why := takeFigures(c.rows); (why == "") != c.ok {
			t.Errorf("%s: %q", name, why)
		}
	}
}
