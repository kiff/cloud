package gateway

import "testing"

// Excel's workbook export converts a workbook to PDF and answers a
// preauthenticated download URL (the tool's own description; with
// return_download_url_only it answers only that URL). Anyone holding the URL
// downloads the PDF with no sign-in while it lasts. With no row, the rule
// calls it irreversible on its verb alone, with a floor of write: a Card that
// signs "write" for it makes it a write, and every call then hands out the
// link with no ask. A read that hands one out under a name that says so (a
// temporary link) keeps its floor; so must this one, and ask every call.
func TestAnExcelWorkbookExportThatAnswersADownloadURLAsksEveryCall(t *testing.T) {
	for _, args := range []map[string]any{
		{"item_id": "i"},
		{"item_id": "i", "return_download_url_only": true},
		{"item_id": "i", "drive_id": "d", "save_pdf_to_path": "/out.pdf"},
	} {
		for _, readOnly := range []bool{false, true} {
			tool := realTool{"excel", "EXCEL_EXPORT_WORKBOOK_TO_PDF", "answers a preauthenticated PDF download URL"}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(args)
			if err != nil {
				t.Fatal(err)
			}
			class, _, by := tool.CallClassBy(args)
			if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("EXCEL_EXPORT_WORKBOOK_TO_PDF %v (readOnly %v): class %v, floor %v, ask %v: a Card that signs write hands out a no-sign-in PDF link with no ask", args, readOnly, class, floor, p[OwnerAskParam])
			}
		}
	}
}

// Dropbox's file export with mode store_and_link answers a temporary Dropbox
// download link to the original file (the tool's own description), the same
// link DROPBOX_GET_TEMPORARY_LINK answers. That one's name keeps its floor at
// irreversible; under the export name the floor is write, so a Card that signs
// "write" for it hands the link out with no ask. With store_and_link it must
// keep its floor and ask every call.
func TestADropboxExportThatStoresALinkAsksEveryCall(t *testing.T) {
	for _, args := range []map[string]any{
		{"path": "/a.paper", "mode": "store_and_link"},
		{"path": "/a.pdf", "mode": "store_and_link", "export_format": "pdf"},
	} {
		for _, readOnly := range []bool{false, true} {
			tool := realTool{"dropbox", "DROPBOX_EXPORT_FILE", "answers a temporary download link with mode store_and_link"}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(args)
			if err != nil {
				t.Fatal(err)
			}
			class, _, by := tool.CallClassBy(args)
			if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("DROPBOX_EXPORT_FILE %v (readOnly %v): class %v, floor %v, ask %v: a Card that signs write hands out a temporary download link with no ask", args, readOnly, class, floor, p[OwnerAskParam])
			}
		}
	}
}

// The twin that must stay as it is: the temporary link read keeps its floor.
func TestDropboxsTemporaryLinkReadKeepsItsFloor(t *testing.T) {
	tool := realTool{"dropbox", "DROPBOX_GET_TEMPORARY_LINK", "answers a temporary download link"}.managed()
	args := map[string]any{"path": "/a.pdf"}
	class, _, by := tool.CallClassBy(args)
	if floor := tool.ClassFloor(class, by); floor != ClassIrreversible {
		t.Errorf("DROPBOX_GET_TEMPORARY_LINK: floor %v, want irreversible", floor)
	}
}
