package gateway

import "testing"

// A finalized invoice answers hosted_invoice_url, "the URL for the hosted
// invoice page, which allows customers to view and pay an invoice", and
// invoice_pdf, "the link to download the PDF for the invoice" (Stripe's
// invoice reference). The hosted page is a private URL that opens with no
// sign-in and shows the customer's details, the amounts and the PDF and
// receipt, valid up to 120 days. So a read that answers them hands out
// access, as a file link's read does, and a Card's count must not answer it:
// each asks on every call. The test fails until it does.
func TestAStripeInvoiceReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"STRIPE_GET_INVOICES_INVOICE", "STRIPE_LIST_INVOICES", "STRIPE_SEARCH_INVOICES"} {
		tool := realTool{"stripe", name, "answers an invoice's hosted page and PDF links"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}
