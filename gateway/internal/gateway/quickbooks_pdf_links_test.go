package gateway

import "testing"

// quickBooksPDFs are QuickBooks' printable PDF downloads that aren't money by
// name: each answers the document's PDF, which the connection service stages
// behind a presigned URL that opens with no sign-in.
var quickBooksPDFs = []string{"QUICKBOOKS_GET_INVOICE_PDF", "QUICKBOOKS_GET_ESTIMATE_PDF", "QUICKBOOKS_GET_PURCHASE_ORDER_PDF",
	"QUICKBOOKS_GET_CREDIT_MEMO_PDF", "QUICKBOOKS_GET_SALESRECEIPT_PDF"}

// Invariant: QuickBooks' printable PDF downloads hand out a link: each is irreversible, asks every call whatever a Card counts and whatever planque's read-only mark says, and the person can't say it only reads
// Category: authority
// Attack: a taf reads an invoice's PDF on a Card that lets reads run, and its answer is a presigned link anyone can open the customer's invoice with
// Refused: each of the five is irreversible with each_call, read-only or not, with no read floor
func TestQuickBooksPDFDownloadsHandOutALink(t *testing.T) {
	for _, name := range quickBooksPDFs {
		for _, readOnly := range []bool{true, false} {
			tool := realTool{"quickbooks", name, ""}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(map[string]any{"id": "130"})
			if err != nil {
				t.Fatal(err)
			}
			if p[ClassParam] != string(ClassIrreversible) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s (read-only %v): class %v, ask %v; want irreversible, each_call", name, readOnly, p[ClassParam], p[OwnerAskParam])
			}
		}
		if got := (realTool{"quickbooks", name, ""}.managed()).HandsOutCalls(); got != HandsOutEvery {
			t.Errorf("%s: class_hands_out %q, want every", name, got)
		}
	}
	fileDownloadGetsNoPersonRead(t, "quickbooks", quickBooksPDFs...)
}
