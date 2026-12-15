package gateway

import (
	"encoding/json"
	"testing"
)

// Cases batch 86 (b-qk-raise-owner-key, the owner's yes on item 89): a tool the owner registers with their own key
// keeps no app (relayApp), so no app table applies to it, its raise-only rows included. Stripe's sign-in tool pinned
// to an operation whose answer hands out a no-sign-in page asks the owner on every call through the relay
// (TestTheStoredStripeReadIsARead). The same tool on the owner's own connection to Stripe's server gets no ask, and a
// Card signed at write runs it. A raise can only add an ask, so it may come from the upstream's host.

func ownerKeyStripeRead(op string, readOnly bool) Tool {
	return Tool{Name: "list_invoices", UpstreamTool: "stripe_api_read", ReadOnly: readOnly, UpstreamURL: "https://mcp.stripe.com/",
		FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"` + op + `"}`)}
}

func asksEveryCallOnOwnerKey(t *testing.T, op string) {
	t.Helper()
	for _, readOnly := range []bool{true, false} {
		tool := ownerKeyStripeRead(op, readOnly)
		c, by := tool.ClassBy()
		if tool.ownerAsk() != OwnerAskEachCall {
			t.Errorf("%s on the owner's own Stripe connection (readOnly %v): class %s by %q, floor %s, ask %q; through the relay it asks each call",
				op, readOnly, c, by, tool.ClassFloor(c, by), tool.ownerAsk())
		}
	}
}

func TestAnOwnerKeyStripeInvoiceReadAsksEveryCall(t *testing.T) {
	asksEveryCallOnOwnerKey(t, "GetInvoices")
}

func TestAnOwnerKeyStripeCheckoutSessionsReadAsksEveryCall(t *testing.T) {
	asksEveryCallOnOwnerKey(t, "GetCheckoutSessions")
}
