package gateway

import "testing"

// OneDrive's item reads take a select, and a driveItem's
// @microsoft.graph.downloadUrl is "a URL that can be used to download this
// file's content. Authentication isn't required with this URL" (Microsoft
// Graph's driveItem reference); selecting it is how Microsoft says to get
// it (driveitem-get-content). A read that asks for it answers a link
// anyone holding it can use, with no sign-in, for about an hour: the
// one-drive table's own rule makes that hands_out link, irreversible, and
// asked on every call. The test fails until such a call is.
func TestAOneDriveReadThatSelectsTheDownloadURLAsksEveryCall(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "select_fields": "id,name,@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_GET_ITEM_BY_PATH", map[string]any{"item_path": "Documents/plan.xlsx", "select_fields": "@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select": "name,@microsoft.graph.downloadUrl"}},
	} {
		tool := realTool{"one-drive", c.name, "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s selecting the download URL: a Card's count answers it (%s=%v)", c.name, ClassParam, p[ClassParam])
		}
	}
}
