package gateway

import "testing"

// moneyReadHandsOutAsksEveryCall: a read that answers a no-sign-in link asks
// the person on every call, whatever its class, so a Card that opens money
// never runs it unasked.
func moneyReadHandsOutAsksEveryCall(t *testing.T, app, name, does string) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		p, err := tool.params(map[string]any{"id": "42"})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall || !tool.handsOut() {
			t.Errorf("%s (readOnly %v): ask %v, handsOut %v: a no-sign-in link runs unasked under a Card that opens money", name, readOnly, p[OwnerAskParam], tool.handsOut())
		}
	}
}

// QuickBooks' payment PDF read downloads the payment's printable PDF, which
// the connection service stages behind a presigned URL that opens with no
// sign-in. It classes money by its name, and money alone runs within an
// opened Card's count with no ask: the link to the customer's payment goes out.
func TestAQuickBooksPaymentPDFReadAsksEveryCall(t *testing.T) {
	moneyReadHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_PAYMENT_PDF", "answers a staged file's presigned link")
}

// The same for the refund receipt's printable PDF.
func TestAQuickBooksRefundReceiptPDFReadAsksEveryCall(t *testing.T) {
	moneyReadHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_REFUND_RECEIPT_PDF", "answers a staged file's presigned link")
}
