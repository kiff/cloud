package gateway

import "testing"

// Google Sheets' two exports answer the spreadsheet as a file (XLSX, ODS,
// PDF, ZIP, CSV or TSV, or one tab as a PDF), and the connection service
// stages every file a tool returns and answers a presigned URL to it, valid
// an hour by default and up to a day, that opens with no sign-in. Google
// Docs' PDF export and Google Drive's exports ask every call for that
// reason; these two class as irreversible with no ask, so a Card that opens
// one hands the link out on every call.
func TestAGoogleSheetsExportAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesheets", "GOOGLESHEETS_EXPORT_DRIVE_FILE", "answers the spreadsheet as a file, staged behind a presigned URL",
		map[string]any{"file_id": "1AbC", "mime_type": "application/pdf"})
}

func TestAGoogleSheetsTabPDFExportAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesheets", "GOOGLESHEETS_EXPORT_SHEET_AS_PDF", "answers one tab as a PDF file, staged behind a presigned URL",
		map[string]any{"spreadsheet_id": "1AbC", "sheet_id": 0})
}
