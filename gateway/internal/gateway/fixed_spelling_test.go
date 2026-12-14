package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// A fixed argument sent by another spelling is refused as the argument itself
// is, on a reviewed read and on the refund write alike: the call never goes
// on with a second value beside KIFF's. The exact spelling at its fixed
// value, and every other argument, are untouched.
func TestAFixedArgumentByAnotherSpellingIsRefused(t *testing.T) {
	read := stripeRead("GetRefunds")
	refund := Tool{Name: "stripe_refund", App: "stripe", UpstreamTool: "stripe_api_write", Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"PostRefunds","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"livemode":{"type":"boolean"},"charge":{"type":"string"},"amount":{"type":"integer"}},"additionalProperties":false}`)}
	for name, tl := range map[string]Tool{"the read": read, "the refund": refund} {
		for _, args := range []map[string]any{
			{"charge": "ch_1", "Stripe_Api_Operation_Id": "GetChargesCharge"},
			{"charge": "ch_1", "stripe_api_operation_id[]": "GetChargesCharge"},
			{"charge": "ch_1", "LiveMode": true},
			{"charge": "ch_1", "livemode[]": true},
			// Encoded as a form body would decode them: once, twice, with +
			// or %20 for a space, and a letter encoded.
			{"charge": "ch_1", "livemode%5B%5D": true},
			{"charge": "ch_1", "livemode%255B%255D": true},
			{"charge": "ch_1", "+livemode+": true},
			{"charge": "ch_1", "%20livemode%20": true},
			{"charge": "ch_1", "LIVE%4dODE": true},
			{"charge": "ch_1", "stripe_api_operation_id%5B%5D": "GetChargesCharge"},
		} {
			sent, err := tl.withFixed(args)
			if err == nil || !strings.Contains(err.Error(), "which KIFF sets for this tool") {
				t.Errorf("%s %v: not refused: %v %v", name, args, sent, err)
			}
		}
		sent, err := tl.withFixed(map[string]any{"charge": "ch_1"})
		if err != nil || sent["livemode"] != false {
			t.Errorf("%s, a plain call: %v %v", name, sent, err)
		}
	}
}

// A tool KIFF fixes arguments for takes only the arguments its schema names,
// by their exact keys: every other spelling of a fixed one is refused,
// whatever a vendor's server would make of it, and a plain call still goes
// with KIFF's values.
func TestAFixedToolTakesOnlyTheArgumentsItsSchemaNames(t *testing.T) {
	refund := Tool{Name: "stripe_refund", App: "stripe", UpstreamTool: "stripe_api_write", Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"PostRefunds","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"livemode":{"type":"boolean"},"charge":{"type":"string"},"amount":{"type":"integer"}},"additionalProperties":false}`)}
	for _, k := range []string{"livemode%5B%5D", "livemode%5b%5d", "%6Civemode", "livemode%255B%255D", "livemode.x", "livemode]",
		"livemode\x00", "livemode​", "livemode%20", "live_mode", "stripe_api_operation_id%5B%5D", "params", "Amount", "amount%5B%5D"} {
		if sent, err := refund.withFixed(map[string]any{"charge": "ch_1", k: true}); err == nil {
			t.Errorf("%q: sent %v", k, sent)
		}
	}
	sent, err := refund.withFixed(map[string]any{"charge": "ch_1", "amount": 500})
	if err != nil || sent["livemode"] != false || sent["stripe_api_operation_id"] != "PostRefunds" || sent["amount"] != 500 {
		t.Errorf("a plain call: %v %v", sent, err)
	}
	// A fixed tool whose schema names nothing takes nothing of its own.
	bare := refund
	bare.InputSchema = nil
	if sent, err := bare.withFixed(map[string]any{"charge": "ch_1"}); err == nil {
		t.Errorf("no schema: sent %v", sent)
	}
	// A refund case's request id is KIFF's to keep, never the vendor's, and is taken.
	cased := refund
	cased.Case = &CaseProfile{}
	if _, err := cased.withFixed(map[string]any{"charge": "ch_1", RequestArg: "req_1"}); err != nil {
		t.Errorf("a case's request id: %v", err)
	}
	if _, err := refund.withFixed(map[string]any{"charge": "ch_1", RequestArg: "req_1"}); err == nil {
		t.Error("a request id on a tool with no case was taken")
	}
	// A tool KIFF fixes nothing for is as it was: its schema isn't enforced here.
	free := Tool{Name: "notes", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}
	if _, err := free.withFixed(map[string]any{"other": 1}); err != nil {
		t.Errorf("a tool with nothing fixed: %v", err)
	}
}
