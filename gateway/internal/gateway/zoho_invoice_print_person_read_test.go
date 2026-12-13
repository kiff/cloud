package gateway

import "testing"

// Zoho Invoice's bulk prints export the invoices or estimates as one PDF
// ("Export invoices as pdf and print them"), so each answers with a file,
// which the connection service hands out as a presigned link that opens
// with no sign-in. The person may not say they only read.
func TestAZohoInvoicePrintGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "zoho_invoice", "ZOHO_INVOICE_PRINT_INVOICES", "ZOHO_INVOICE_PRINT_ESTIMATES")
}
