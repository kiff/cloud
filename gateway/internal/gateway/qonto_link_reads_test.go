package gateway

import "testing"

// Qonto's own MCP tool reference: "Presigned url, file_url and download_url
// values are short-lived credentials." A receipt's or a statement's link, an
// export's download and a quote's public link each open with no Qonto
// sign-in, and an upload link lets whoever holds it write to the account's
// storage. Its Business API reference adds an invoice's and a credit note's
// public page, which open with no sign-in too, and a quote's on its list.
// Each of these hands out access, so each asks its owner on every call,
// marked read-only or not, whatever a Card counts.
func TestQontosReadsThatHandOutLinksAskEveryCall(t *testing.T) {
	for _, name := range []string{
		"get_attachment",               // "a short-lived presigned url"
		"list_transaction_attachments", // "Each entry exposes a short-lived url."
		"list_statements",              // "Each file_url is a short-lived presigned credential."
		"get_statement",                // "The file_url is a credential; treat it like a password."
		"get_quote",                    // "Fetch one quote with the public quote_url."
		"export_transactions",          // "a 30-minute download_url"
		"export_transaction_attachments",
		"request_attachment_upload", // "a short-lived write credential to object storage"
		// Qonto's Business API reference, whose objects these answer whole:
		// invoice_url: "URL of the invoice public page, accessible without
		// authentication for 180 days after issuance"
		"list_client_invoices",
		"list_credit_notes", // credit_note_url: "URL of the credit note public page, accessible without authentication."
		"get_credit_note",
		"list_quotes", // quote_url: "Public URL to view the quote"
	} {
		for _, ro := range []bool{true, false} {
			tool := appTool("qonto", name, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", name, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("qonto", name); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", name, tt.handsOut, HandsOutLink)
		}
	}
	// Qonto's references name no link on get_supplier_invoice; a live read
	// decides it. get_client_invoice answers invoice_url, but KIFF reads the
	// invoice through it to show the owner what a finalise or a send approves
	// (invoice_ask), so it stays a read until that read runs apart from the
	// agent's own calls.
	for _, name := range []string{"get_supplier_invoice", "get_client_invoice"} {
		if got := appTool("qonto", name, true).HandsOutCalls(); got == HandsOutEvery {
			t.Errorf("%s: hands out on every call, want a plain read for now", name)
		}
	}
}
