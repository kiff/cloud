package gateway

import "testing"

// A hands_out_unless rule lets a call through as a read when its own select
// leaves the link out. KIFF can only know that from an argument the vendor
// reads: a select the tool doesn't take, or one spelled other than the
// vendor's own name ("Select" for select), is an argument the vendor may
// drop, and then the answer carries @microsoft.graph.downloadUrl as if no
// select were sent. Unknown is closed: such a call still asks every call.
func selectTheToolDoesNotTakeAsks(t *testing.T, cases []struct {
	app, name string
	args      map[string]any
}) {
	t.Helper()
	for _, c := range cases {
		tool := realTool{c.app, c.name, "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s %s %v: class %v, ask %v: a select the vendor doesn't read lets the download link through as a read", c.app, c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// Excel's two list reads take no select at all (drive_id, item_id or path,
// skip_token, top), so they always answer the link.
func TestAnExcelListReadWithASelectItDoesNotTakeStillAsks(t *testing.T) {
	selectTheToolDoesNotTakeAsks(t, []struct {
		app, name string
		args      map[string]any
	}{
		{"excel", "EXCEL_LIST_FILES", map[string]any{"path": "Documents", "select": "id,name"}},
		{"excel", "EXCEL_LIST_DRIVE_ITEM_CHILDREN", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "id,name"}},
	})
}

// A drive-item read's select counts only under the name the tool takes, as
// the vendor spells it: Teams' select, OneDrive's select_fields on its item
// reads.
func TestADriveItemReadWithASelectUnderAnotherNameStillAsks(t *testing.T) {
	selectTheToolDoesNotTakeAsks(t, []struct {
		app, name string
		args      map[string]any
	}{
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "Select": "id,name"}},
		{"outlook", "OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "SELECT": "id"}},
		{"one-drive", "ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "select": "id,name"}},
		{"one-drive", "ONE_DRIVE_GET_ITEM_BY_PATH", map[string]any{"item_path": "Documents/plan.xlsx", "Select_Fields": "id"}},
	})
}
