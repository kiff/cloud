package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOnlyPinsAPermitCanSignAreKept(t *testing.T) {
	ok := []VendorPin{{Path: "status", Value: "draft"}, {Path: "report_einvoicing", Value: false}, {Path: "metadata.kiff_op", Marker: true}}
	if msg := VendorPinsRefusal(ok); msg != "" {
		t.Fatal(msg)
	}
	for name, pins := range map[string][]VendorPin{
		"no value":            {{Path: "status"}},
		"a marker with value": {{Path: "m", Marker: true, Value: "x"}},
		"twice":               {{Path: "status", Value: "draft"}, {Path: "status", Value: "x"}},
		"an index":            {{Path: "lines.0.status", Value: "draft"}},
		"a number, unfixed":   {{Path: "amount", Value: json.Number("5")}},
		"upper case":          {{Path: "Status", Value: "draft"}},
		"a hyphen":            {{Path: "a-b", Value: "draft"}},
		"too deep":            {{Path: "a.b.c.d.e", Value: "x"}},
		"more than the most":  make([]VendorPin, MaxVendorPins+1),
	} {
		if VendorPinsRefusal(pins) == "" {
			t.Errorf("%s: kept", name)
		}
	}
}

// With its draft pin signed, create_client_invoice is a write because the
// permit signs status = draft, whatever the agent's own status says; with
// no pin signed, the agent's argument decides, as before.
func TestASignedDraftPinMakesTheInvoiceAWrite(t *testing.T) {
	pins := []VendorPin{{Path: "status", Value: "draft"}}
	signed := Tool{Name: "create_client_invoice_q1", UpstreamTool: "create_client_invoice", App: "qonto", VendorPins: pins, PinsSigned: true}
	for _, args := range []map[string]any{{}, {"status": "unpaid"}, {"status": "draft"}} {
		if c, _ := signed.CallClass(args); c != ClassWrite {
			t.Errorf("signed, %v: %s", args, c)
		}
	}
	unsigned := signed
	unsigned.PinsSigned = false
	if c, _ := unsigned.CallClass(map[string]any{}); c != ClassIrreversible {
		t.Errorf("unsigned, no status: %s", c)
	}
	if c, _ := unsigned.CallClass(map[string]any{"status": "draft"}); c != ClassWrite {
		t.Errorf("unsigned, status draft: %s", c)
	}
	// A pin of another value, or a marker there, never lowers it.
	other := signed
	other.VendorPins = []VendorPin{{Path: "status", Value: "unpaid"}}
	if c, _ := other.CallClass(map[string]any{"status": "draft"}); c != ClassIrreversible {
		t.Errorf("a pin of unpaid: %s", c)
	}
}

// A value the connection fixes lowers no call, whoever's relay holds its pins:
// the call is read by what it says itself, and one that says otherwise than
// what's sent is never lowered by it.
func TestAFixedValueLowersNoCall(t *testing.T) {
	tool := Tool{Name: "create_client_invoice_q1", UpstreamTool: "create_client_invoice", App: "qonto", PinsSigned: true,
		VendorPins: []VendorPin{{Path: "status", Value: "draft", Fixed: true}}}
	if c, _ := tool.CallClass(map[string]any{}); c != ClassIrreversible {
		t.Errorf("fixed at draft, the call says nothing: %s", c)
	}
	tool.VendorPins[0].Value = "unpaid"
	if c, _ := tool.CallClass(map[string]any{"status": "draft"}); c != ClassIrreversible {
		t.Errorf("fixed at unpaid, the call says draft: %s", c)
	}
	tool.VendorPins = nil
	if c, _ := tool.CallClass(map[string]any{"status": "draft"}); c != ClassWrite {
		t.Errorf("nothing fixed, the call says draft: %s", c)
	}
}

// A call that sets a value its connection fixes is refused, naming where, so
// nobody is asked about one value while another is sent. One that doesn't goes
// on with its own arguments, and the fixed value isn't among them.
func TestACallThatSetsAFixedValueIsRefused(t *testing.T) {
	tool := Tool{Name: "coupon", VendorPins: []VendorPin{{Path: "parameters.percent_off", Value: json.Number("50"), Fixed: true},
		{Path: "account", Value: "acct_1"}}}
	for name, args := range map[string]map[string]any{
		"another value": {"parameters": map[string]any{"percent_off": json.Number("90")}},
		"the same one":  {"parameters": map[string]any{"percent_off": json.Number("50")}},
		"none":          {"parameters": map[string]any{"percent_off": nil}},
	} {
		if _, err := tool.withFixed(args); err == nil || !strings.Contains(err.Error(), "parameters.percent_off is fixed") {
			t.Errorf("%s: %v", name, err)
		}
	}
	args, err := tool.withFixed(map[string]any{"name": "Spring", "parameters": map[string]any{"name": "Spring"}, "account": "acct_1"})
	if err != nil || len(args) != 3 {
		t.Errorf("a call that sets none: %v %v", args, err)
	}
}
