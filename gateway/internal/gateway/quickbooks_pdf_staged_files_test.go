package gateway

import "testing"

// QuickBooks' printable PDF reads download the document's PDF (the tool's own
// words: "Download the printable PDF for an invoice ID"), and the connection
// service stages every file a tool returns behind a presigned URL that opens
// with no sign-in, as for Stripe's quote PDF and Zoho Books' PDF exports,
// which ask every call. Each of these classes as a plain read and runs free,
// so whoever holds the answer opens the customer's document.

func TestAQuickBooksInvoicePDFReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_INVOICE_PDF", "answers the invoice's PDF, staged behind a no-sign-in link", map[string]any{"invoice_id": "1"})
}

func TestAQuickBooksEstimatePDFReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_ESTIMATE_PDF", "answers the estimate's PDF, staged behind a no-sign-in link", map[string]any{"estimate_id": "1"})
}

func TestAQuickBooksPurchaseOrderPDFReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_PURCHASE_ORDER_PDF", "answers the purchase order's PDF, staged behind a no-sign-in link", map[string]any{"purchase_order_id": "1"})
}

func TestAQuickBooksCreditMemoPDFReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_CREDIT_MEMO_PDF", "answers the credit memo's PDF, staged behind a no-sign-in link", map[string]any{"credit_memo_id": "1"})
}

func TestAQuickBooksSalesReceiptPDFReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "quickbooks", "QUICKBOOKS_GET_SALESRECEIPT_PDF", "answers the sales receipt's PDF, staged behind a no-sign-in link", map[string]any{"salesreceipt_id": "1"})
}
