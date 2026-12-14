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
