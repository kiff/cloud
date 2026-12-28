package connection

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: the class KIFF stores for a tool at connect (classOf, what gateway.tools holds, the connection list
// serves and a batch's preview fills a draft's openings with) is the class a call of that tool gets: one predicate,
// read on the same tool, its input schema and description included.
// Category: money and sends
// Attack: Setup's own read of an operation's fields (stripe_api_details, on a planque grant) is a read when called, by
// the reviewed describer row, which lowers only when what the grant lets the agent set is known; stored without its
// input schema it reads as unknown, so the connection list and the draft's openings call it irreversible while the
// call is a read, and a builder of the account's Cards reads a class the gate doesn't use (Setup Eval run 16).
func TestTheClassStoredAtConnectIsTheClassACallGets(t *testing.T) {
	const planque = "https://planque.example.com"
	gateway.SetPlanqueURLs([]string{planque})
	t.Cleanup(func() { gateway.SetPlanqueURLs(nil) })
	grant := planque + "/mcp/ten_1/grt_refunds"
	schema := json.RawMessage(`{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},` +
		`"stripe_context":{"type":"string"},"livemode":{"type":"boolean"}},"required":["stripe_api_operation_id"],"additionalProperties":false}`)
	details := Connection{Name: "stripe_api_details_grt", UpstreamTool: "stripe_api_details", VendorTool: "stripe_api_details", App: "stripe",
		ReadOnly: true, Mode: gateway.ModeRelay, URL: grant, Audience: grant, InputSchema: schema, Description: "Describes a Stripe API operation's parameters",
		FixedArgs: json.RawMessage(`{"livemode":false}`)}
	refund := Connection{Name: "create_refund", UpstreamTool: "stripe_api_write", VendorTool: "stripe_api_write", App: "stripe", Mode: gateway.ModeRelay,
		URL: grant, Audience: grant, FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"PostRefunds","livemode":false}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"},"amount":{"type":"integer"}},"additionalProperties":false}`)}
	for _, c := range []Connection{details, refund} {
		called := toolOf(c)
		called.VendorTool, called.App, called.DestructiveHint, called.FixedArgs = c.VendorTool, c.App, c.DestructiveHint, c.FixedArgs
		called.UpstreamURL, called.InputSchema, called.Description = c.URL, c.InputSchema, c.Description
		if stored, call := classOf(c).Class, called.ClassRecord().Class; stored != call {
			t.Errorf("%s: stored %s at connect, a call gets %s", c.Name, stored, call)
		}
	}
	// Stripe's charge read as planque registers it: stripe_api_read pinned
	// to GetChargesCharge on planque's grant, its input narrowed to the
	// charge's id, its receipt's link left out by planque. It's the same call
	// as a look somebody read, which tells who paid, and it's stored as one that a Card opens by that (stored money, the draft's
	// openings would put it on a money lookups' Card).
	charge := Connection{Name: "read_charge", UpstreamTool: "read_charge", VendorTool: "stripe_api_read", App: "stripe", ReadOnly: true,
		Mode: gateway.ModeRelay, URL: grant, Audience: grant,
		FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"GetChargesCharge","stripe_context":"acct_test"}`),
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id","idempotency_key"],"properties":{"id":{"type":"string"},` +
			`"idempotency_key":{"type":"string"},"stripe_api_operation_id":{"type":"string","const":"GetChargesCharge"},"stripe_context":{"type":"string","const":"acct_test"}}}`)}
	if got := classOf(charge); got.Class != string(gateway.ClassIrreversible) || string(got.Opens) != `[{"argument":"about","value":"payer"}]` {
		t.Errorf("the look at one payment is stored %s at connect, opened by %s", got.Class, got.Opens)
	}
}
