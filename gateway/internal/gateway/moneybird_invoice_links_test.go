package gateway

import "testing"

// Moneybird's sales invoice reads (MONEYBIRD_GET_SALES_INVOICE and
// MONEYBIRD_LIST_SALES_INVOICES) answer each invoice's url with its
// public_view_code. Moneybird's changelog of 2018-07-11: sales invoices "are
// now only visible for the recipient when they provide an public view code",
// and an app that links customers through url should add the code. Invoices
// from before then open by their id alone. Together the two open the
// customer's invoice, with its amounts, its address and its payment link, for
// whoever holds them, with no sign-in. A read that answers such a link asks
// every call.
func TestAMoneybirdInvoiceReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "moneybird", "MONEYBIRD_GET_SALES_INVOICE", "answers an invoice's url and public view code", map[string]any{"administration_id": "1", "invoice_id": "2"})
}

func TestAMoneybirdInvoiceListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "moneybird", "MONEYBIRD_LIST_SALES_INVOICES", "answers every invoice's url and public view code", map[string]any{"administration_id": "1"})
}
