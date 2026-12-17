package gateway

import "testing"

// bexio's paystub download answers the payslip PDF as a file (bexio's own
// reference: downloadPaystubPdf, application/pdf), and the connection service
// stages every file a tool returns behind a presigned URL that opens with no
// sign-in for an hour by default (its data-retention page), as for
// QuickBooks' PDFs. It classes money by its name, and money alone runs within
// an opened Card's count with no ask: whoever holds the answer opens a
// person's payslip.
func TestABexioPaystubDownloadAsksEveryCall(t *testing.T) {
	args := map[string]any{"employee_id": "1", "year": 2026, "month": 11}
	for _, readOnly := range []bool{false, true} {
		tool := realTool{"bexio", "BEXIO_DOWNLOAD_PAYSTUB_PDF", "answers a person's payslip PDF, staged behind a no-sign-in link"}.managed()
		tool.ReadOnly = readOnly
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall || !tool.handsOut() {
			t.Errorf("readOnly %v: ask %v, handsOut %v: a payslip's no-sign-in link runs unasked", readOnly, p[OwnerAskParam], tool.handsOut())
		}
	}
}
