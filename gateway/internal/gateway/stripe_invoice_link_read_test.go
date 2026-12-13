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

// An open Checkout Session answers url, Stripe's hosted payment page: it opens
// with no sign-in, shows the amount, the line items and the customer's email
// where set, and lets anyone holding it pay. Retrieving and listing sessions,
// and the POST that edits one's metadata (it answers the session whole), hand
// that page out, so each asks on every call.
func TestAStripeCheckoutSessionReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"STRIPE_RETRIEVE_CHECKOUT_SESSION", "STRIPE_LIST_CHECKOUT_SESSIONS", "STRIPE_POST_V1_CHECKOUT_SESSIONS_RETRIEVE_A_CHECKOUT"} {
		tool := realTool{"stripe", name, "answers a session's hosted payment page"}.managed()
		tool.ReadOnly = name != "STRIPE_POST_V1_CHECKOUT_SESSIONS_RETRIEVE_A_CHECKOUT"
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible and reviewed from the table", name, c, by)
		}
	}
}

// A credit note answers pdf, the link to download its PDF, from the same
// hosted pages as an invoice's invoice_pdf. The credit note rows are
// irreversible by the rule's word, which a Card's count answers once opened;
// the link makes each read ask on every call instead. Its lines answer no
// link and stay as they were.
func TestAStripeCreditNoteReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"STRIPE_GET_CREDIT_NOTES_ID", "STRIPE_LIST_CREDIT_NOTES"} {
		tool := realTool{"stripe", name, "answers a credit note's PDF link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
	// The update answers the credit note whole, its pdf with it, and is reviewed irreversible from the table.
	upd := realTool{"stripe", "STRIPE_POST_V1_CREDIT_NOTES_CREDIT_NOTE2", "answers the updated credit note's PDF link"}.managed()
	if c, by := upd.ClassBy(); c != ClassIrreversible || by != "" || !upd.classReviewed(c) {
		t.Errorf("STRIPE_POST_V1_CREDIT_NOTES_CREDIT_NOTE2: %s by %q, want irreversible and reviewed from the table", c, by)
	}
	tool := realTool{"stripe", "STRIPE_GET_CREDIT_NOTES_CREDIT_NOTE_LINES", "answers a credit note's lines"}.managed()
	tool.ReadOnly = true
	p, err := tool.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if asksEveryCall(p) {
		t.Errorf("STRIPE_GET_CREDIT_NOTES_CREDIT_NOTE_LINES asks on every call: %v", p)
	}
}

// A void answers the voided invoice or credit note whole. A voided invoice was
// finalized, so it keeps hosted_invoice_url and invoice_pdf; a voided credit
// note keeps its pdf. Each opens with no sign-in, so each void asks on every
// call, as the reads that answer the same links do. Each is irreversible and
// reviewed from the table.
func TestAStripeVoidAsksEveryCall(t *testing.T) {
	for _, name := range []string{
		"STRIPE_VOID_CREDIT_NOTE", "STRIPE_VOID_INVOICE", "STRIPE_POST_INVOICES_INVOICE_VOID",
		"STRIPE_POST_V1_INVOICES_VOID_AN_INVOICE", "STRIPE_POST_V1_INVOICES_FINALIZE_VOID_AN_INVOICE",
		"STRIPE_POST_V1_INVOICES_SEND_VOID_AN_INVOICE",
	} {
		tool := realTool{"stripe", name, "answers the voided document's links"}.managed()
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible and reviewed from the table", name, c, by)
		}
	}
}
