package gateway

import (
	"encoding/json"
	"testing"
)

// pinnedCharge is stripe_api_read pinned to op, as planque's refunds
// connection and a Coach-drafted direct connection make the charge read.
func pinnedCharge(op string) Tool {
	return Tool{Name: "get_charge", App: "stripe", UpstreamTool: "stripe_api_read", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`)}
}

// Invariant: stripe_api_read pinned to GetChargesCharge is a read by its reviewed row: planque answers only the
// charge's own fields from an allow-list, never its receipt_url, so it hands nothing out and asks nothing on its own;
// the money word in its operation doesn't raise it back, and no twin raises it either
// Category: money and sends
// Attack: the refund job's lookup waits for the owner on every call (its answer no longer holds a link), or the row
// lowers a spelling, a tool or an app it doesn't name
func TestThePinnedChargeReadIsARead(t *testing.T) {
	pin := pinnedCharge("GetChargesCharge")
	if c, by := pin.ClassBy(); c != ClassRead || by != "" {
		t.Errorf("the pinned charge read: %s (%q), want read", c, by)
	}
	if pin.handsOut() || pin.ownerAsk() != "" {
		t.Errorf("the pinned charge read: hands out %v, asks %q; want neither", pin.handsOut(), pin.ownerAsk())
	}
	p, err := pin.params(map[string]any{"id": "ch_1"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
		t.Errorf("the pinned charge read's parameters: asks %v, class %v", p[OwnerAskParam], p[ClassParam])
	}

	// Stripe's named charge read reaches planque by a managed connector, whose answer planque doesn't cut: it
	// keeps its receipt_url, so it stays money and asks each call.
	named := Tool{Name: "STRIPE_RETRIEVE_CHARGE", App: "stripe", ReadOnly: true, Universal: true}
	if c, _ := named.ClassBy(); c != ClassMoney || named.ownerAsk() != OwnerAskEachCall {
		t.Errorf("STRIPE_RETRIEVE_CHARGE: %s, asks %q; want money, each call", c, named.ownerAsk())
	}
	// The charges list and search answer whole charges, receipt_url included: they still ask as their twins do.
	for op, twin := range map[string]string{"GetCharges": "STRIPE_LIST_CHARGES", "GetChargesSearch": "STRIPE_SEARCH_CHARGES"} {
		pinnedLinkAsks(t, op, twin)
	}

	// The row is that exact pair: any other spelling, tool or app is classed as without it.
	for name, tool := range map[string]Tool{
		"another spelling": pinnedCharge("getchargescharge"),
		"spaced":           pinnedCharge("GetChargesCharge "),
		"another tool":     func() Tool { t := pinnedCharge("GetChargesCharge"); t.UpstreamTool = "stripe_api_get"; return t }(),
		"another app":      func() Tool { t := pinnedCharge("GetChargesCharge"); t.App = "processor"; return t }(),
		"not read-only":    func() Tool { t := pinnedCharge("GetChargesCharge"); t.ReadOnly = false; return t }(),
		"money marked":     func() Tool { t := pinnedCharge("GetChargesCharge"); t.Money = true; return t }(),
		"expand open": func() Tool {
			t := pinnedCharge("GetChargesCharge")
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"expand":{"type":"array"}},"additionalProperties":false}`)
			return t
		}(),
	} {
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s: read, want it classed as without the row", name)
		}
	}
}
