package gateway

import "testing"

// Shippo's label reads, served by planque's API-key connector (shippo-key@1,
// "Read one shipping label" and "List the shipping labels", Shippo's
// GetTransaction and ListTransactions). A Transaction answers label_url, in
// Shippo's reference "A URL pointing directly to the label", which expires by
// an Expires query parameter it carries: a signed link that opens the paid
// postage label, with the recipient's name and address, for whoever holds it,
// with no sign-in. It also answers commercial_invoice_url and qr_code_url, the
// same kind of direct link. A read that answers such a link asks every call.
func TestAShippoLabelReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "shippo", "GetTransaction", "answers a transaction's label_url", map[string]any{"TransactionId": "abc123"})
}

func TestAShippoLabelListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "shippo", "ListTransactions", "answers every transaction's label_url", map[string]any{})
}
