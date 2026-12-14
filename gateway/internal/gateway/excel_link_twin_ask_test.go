package gateway

import "testing"

// Excel's workbook sharing link is Microsoft Graph's driveItem createLink on the
// workbook's item: it makes (or returns the app's existing) sharing link and
// answers its webUrl. With no scope sent, Graph makes the organization's default
// link type, which an administrator may set to anonymous: anyone with the link
// opens the workbook with no sign-in, until it's removed. Its twin
// ONE_DRIVE_CREATE_LINK, the same call on any drive item, hands out a link and
// asks on each call. The Excel tool is held at irreversible but asks nothing per
// call, so a Card that opens irreversible for Excel lets every new link go out
// with no ask. It asks as its twin does, at either ReadOnly value.
func TestAnExcelWorkbookSharingLinkAsksAsItsOneDriveTwinDoes(t *testing.T) {
	twin := realTool{"one-drive", "ONE_DRIVE_CREATE_LINK", "creates a sharing link"}.managed()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{"excel", "EXCEL_CREATE_WORKBOOK_SHARING_LINK", "creates a sharing link for a workbook"}.managed()
		tool.ReadOnly = readOnly
		if got, want := tool.ownerAsk(), twin.ownerAsk(); got != want || want != "each_call" {
			t.Errorf("EXCEL_CREATE_WORKBOOK_SHARING_LINK (readOnly %v): ask %q, its twin's %q (want each_call)", readOnly, got, want)
		}
	}
}
