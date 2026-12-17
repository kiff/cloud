package gateway

import "testing"

// bexio's paystub download answers the payslip PDF as a file (bexio's own
// reference: downloadPaystubPdf, application/pdf), and the connection service
// stages every file a tool returns behind a presigned URL that opens with no
// sign-in for an hour by default (its data-retention page), as for
// QuickBooks' PDFs. It classes as a plain read and runs free, so whoever
// holds the answer opens a person's payslip.
func TestABexioPaystubDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "bexio", "BEXIO_DOWNLOAD_PAYSTUB_PDF", "answers a person's payslip PDF, staged behind a no-sign-in link", map[string]any{"employee_id": "1", "year": 2026, "month": 11})
}
