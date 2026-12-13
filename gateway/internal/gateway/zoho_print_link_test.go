package gateway

import "testing"

// Zoho Invoice's and Zoho Books' bulk prints export the documents they name
// as one PDF, which the connection service hands out as a presigned link
// that opens with no sign-in. Each is held by its reviewed row, so it asks
// its owner on every call whatever a Card counts, and no one may say it
// only reads, whether or not the app marks it a read.
func TestAZohoBulkPrintAsksEveryCallByItsRow(t *testing.T) {
	for _, c := range [][2]string{
		{"zoho-invoice", "ZOHO_INVOICE_PRINT_INVOICES"},
		{"zoho-invoice", "ZOHO_INVOICE_PRINT_ESTIMATES"},
		{"zoho-books", "ZOHO_BOOKS_BULK_PRINT_INVOICES"},
		{"zoho-books", "ZOHO_BOOKS_PRINT_BULK_ESTIMATES"},
		{"zoho-books", "ZOHO_BOOKS_PRINT_BULK_SALES_ORDERS"},
	} {
		for _, readOnly := range []bool{true, false} {
			tool := realTool{c[0], c[1], "exports documents as a PDF"}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			if p[OwnerAskParam] != "each_call" || p[ClassByParam] == ClassByUnknown {
				t.Errorf("%s (read mark %v): not held by a reviewed hands_out row (%s=%v %s=%v)", c[1], readOnly, OwnerAskParam, p[OwnerAskParam], ClassByParam, p[ClassByParam])
			}
			if cl, by := tool.ClassBy(); tool.PersonMaySayRead(cl, by) {
				t.Errorf("%s (read mark %v): the person may say it only reads", c[1], readOnly)
			}
		}
	}
}
