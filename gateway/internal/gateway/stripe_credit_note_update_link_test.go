package gateway

import "testing"

// Updating a credit note answers the updated credit note, with its pdf, "the
// link to download the PDF of the credit note" (Stripe's credit note
// reference), on the same pay.stripe.com pages as an invoice's invoice_pdf,
// which open with no sign-in. The credit note reads ask on every call for that
// link; the update answers the same link, so it asks too, as the Checkout
// Session's metadata edit does.
func TestAStripeCreditNoteUpdateAsksEveryCall(t *testing.T) {
	tool := realTool{"stripe", "STRIPE_POST_V1_CREDIT_NOTES_CREDIT_NOTE2", "answers the credit note with its PDF link"}.managed()
	p, err := tool.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !asksEveryCall(p) {
		t.Errorf("STRIPE_POST_V1_CREDIT_NOTES_CREDIT_NOTE2: a Card's count answers it (%s=%v)", ClassParam, p[ClassParam])
	}
}
