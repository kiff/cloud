package gateway

import "testing"

// bexioLinkReads answer a no-sign-in link. A sales document's read answers its
// network_link, the link bexio mails to the customer, who has no bexio login.
// The invoice and reminder PDFs are said only to "return" the PDF, so they may
// come back as a staged file behind a presigned link; the class that asks wins.
// The quote and order PDFs answer their content inside the answer and stay reads.
var bexioLinkReads = []string{
	"BEXIO_GET_INVOICE", "BEXIO_LIST_INVOICES", "BEXIO_SEARCH_INVOICES",
	"BEXIO_GET_QUOTE", "BEXIO_LIST_QUOTES", "BEXIO_SEARCH_QUOTES",
	"BEXIO_GET_ORDER", "BEXIO_LIST_ORDERS", "BEXIO_SEARCH_ORDERS",
	"BEXIO_GET_INVOICE_PDF", "BEXIO_GET_INVOICE_REMINDER_PDF",
}

// attioHeldReads answer the workspace's own records, with no token, no file
// and no link that opens without Attio's sign-in. Their names have no verb a
// rule knows, so without a row each is held as unknown and asked on every
// call; held by review, a Card's count answers it.
var attioHeldReads = []string{
	"ATTIO_PEOPLE_GET_PERSON", "ATTIO_PEOPLE_LIST_PERSONS",
	"ATTIO_POST_V2_LISTS_LIST_ENTRIES_QUERY", "ATTIO_POST_V2_OBJECTS_OBJECT_RECORDS_QUERY",
}

func appTool(app, name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: app, ReadOnly: readOnly, Universal: true}
}

func TestEachBexioReadThatAnswersANoSignInLinkAsksEveryCall(t *testing.T) {
	if len(bexioLinkReads) != 11 {
		t.Fatalf("%d link reads, want 11", len(bexioLinkReads))
	}
	for _, n := range bexioLinkReads {
		for _, ro := range []bool{true, false} {
			tool := appTool("bexio", n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("bexio", n); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutLink)
		}
	}
}

// A PDF whose content comes back inside the answer is the business's own
// document: no row, a read by its verb.
func TestABexioPDFAnsweredInsideTheAnswerStaysARead(t *testing.T) {
	for _, n := range []string{"BEXIO_GET_QUOTE_PDF", "BEXIO_GET_ORDER_PDF"} {
		if TableNames("bexio", n) {
			t.Errorf("%s: has a row, but its PDF comes back as base64 inside the answer", n)
		}
		if c, _ := appTool("bexio", n, true).ClassBy(); c != ClassRead {
			t.Errorf("%s: %s, want read", n, c)
		}
	}
}

func TestEachHeldAttioReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(attioHeldReads) != 4 {
		t.Fatalf("%d held reads, want 4", len(attioHeldReads))
	}
	for _, n := range attioHeldReads {
		tool := appTool("attio", n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := appTool("attio", n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
