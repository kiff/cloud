package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// Invariant: one act has one class, whichever way it's connected, and finalising an invoice is money unless its connection holds
// Stripe's own collection off.
// Category: money
// Attack: the broad tool fixed to finalising, with auto_advance left out, fixed to true, or left to the agent under another name
func TestFinalisingAnInvoiceIsMoneyUnlessNothingIsCollected(t *testing.T) {
	const closed = `{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"invoice":{"type":"string"},"auto_advance":{"type":"string"}},"additionalProperties":false}`
	tool := func(op, more, schema string) Tool {
		return Tool{Name: "bill_ab12", App: "stripe", VendorTool: "stripe_api_write", Mode: ModeRelay,
			FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"` + op + `"` + more + `}`), InputSchema: json.RawMessage(schema)}
	}
	const finalise, off = "PostInvoicesInvoiceFinalize", `,"auto_advance":"false"`
	for name, c := range map[string]struct {
		op, more, schema string
		want             Class
	}{
		"held off":                     {finalise, off, closed, ClassIrreversible},
		"left to the agent":            {finalise, "", closed, ClassMoney},
		"left out":                     {finalise, "", `{"type":"object","properties":{"invoice":{"type":"string"}},"additionalProperties":false}`, ClassMoney},
		"held on":                      {finalise, `,"auto_advance":"true"`, closed, ClassMoney},
		"not as text":                  {finalise, `,"auto_advance":false`, closed, ClassMoney},
		"held under another path":      {finalise, `,"parameters.auto_advance":"false"`, closed, ClassMoney},
		"held, and spelled again":      {finalise, off + `,"Auto_Advance":true`, closed, ClassMoney},
		"held, and inside another":     {finalise, off + `,"parameters":{"auto_advance":true}`, closed, ClassMoney},
		"the agent has it elsewhere":   {finalise, off, `{"type":"object","properties":{"auto_advance":{"type":"string"},"parameters":{"type":"object","properties":{"auto_advance":{"type":"boolean"}},"additionalProperties":false}},"additionalProperties":false}`, ClassMoney},
		"the agent spells it anew":     {finalise, off, `{"type":"object","properties":{"auto_advance":{"type":"boolean"},"AUTO_ADVANCE[]":{"type":"boolean"}},"additionalProperties":false}`, ClassMoney},
		"the agent may set anything":   {finalise, off, `{"type":"object","properties":{"auto_advance":{"type":"string"},"parameters":{"type":"object"}},"additionalProperties":false}`, ClassMoney},
		"what it takes can't be read":  {finalise, off, ``, ClassMoney},
		"spelled another way":          {" post_invoices_invoice_finalize", "", closed, ClassMoney},
		"writing an invoice off":       {"PostInvoicesInvoiceMarkUncollectible", "", closed, ClassMoney},
		"ending a credit":              {"PostBillingCreditGrantsIdVoid", "", closed, ClassMoney},
		"paying one":                   {"PostInvoicesInvoicePay", "", closed, ClassMoney},
		"a void moves nothing":         {"PostInvoicesInvoiceVoid", "", closed, ClassIrreversible},
		"a void of a credit note, too": {"PostCreditNotesIdVoid", "", closed, ClassIrreversible},
	} {
		got, by := tool(c.op, c.more, c.schema).ClassBy()
		if got != c.want || by == ClassByUnknown {
			t.Errorf("%s: %s (%q), want %s", name, got, by, c.want)
		}
	}
	// It's Stripe's, and no other app's.
	other := tool(finalise, "", closed)
	other.App = "acme"
	if got := other.Class(); got == ClassMoney {
		t.Errorf("another app's: %s", got)
	}
	// The same acts by their own names.
	for op, as := range acts["stripe"] {
		if tt, ok := tableEntry("stripe", as.As); !ok || tt.class != ClassMoney {
			t.Errorf("%q does what %s does, which is %s", op, as.As, tt.class)
		}
	}
	if len(acts["stripe"]) != 3 {
		t.Errorf("%d acts", len(acts["stripe"]))
	}
}

func TestAPinnedActNamesAReviewedToolThatRaises(t *testing.T) {
	rows := map[string]tableTool{"STRIPE_FINALIZE_INVOICE": {class: ClassMoney}, "STRIPE_LIST_CUSTOMERS": {class: ClassRead}}
	ops := map[string]operationRow{operationKey("stripe_api_read", "GetRefunds"): {}}
	twin := map[string]pinnedTwin{twinKey("stripe_api_read", "GetInvoices"): {}}
	good := pinnedAct{Tool: "stripe_api_write", Operation: "PostInvoicesInvoiceFinalize", As: "STRIPE_FINALIZE_INVOICE", UnlessFixed: map[string]string{"auto_advance": "false"}, Why: "the same call"}
	if msg := good.fault(rows, ops, twin); msg != "" {
		t.Fatal(msg)
	}
	for want, edit := range map[string]func(*pinnedAct){
		"names no tool":          func(a *pinnedAct) { a.Operation = " _" },
		"says no why":            func(a *pinnedAct) { a.Why = " " },
		"reviewed read row":      func(a *pinnedAct) { a.Tool, a.Operation = "stripe_api_read", "get_refunds" },
		"pinned twin":            func(a *pinnedAct) { a.Tool, a.Operation = "stripe_api_read", "getInvoices" },
		"isn't a reviewed":       func(a *pinnedAct) { a.As = "STRIPE_NOT_A_ROW" },
		"raises nothing":         func(a *pinnedAct) { a.As = "STRIPE_LIST_CUSTOMERS" },
		"an argument that isn't": func(a *pinnedAct) { a.UnlessFixed = map[string]string{" ": "false"} },
	} {
		a := good
		edit(&a)
		if msg := a.fault(rows, ops, twin); !strings.Contains(msg, want) {
			t.Errorf("fault %q, want %q", msg, want)
		}
	}
}
