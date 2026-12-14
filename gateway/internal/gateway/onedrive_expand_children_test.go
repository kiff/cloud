package gateway

import "testing"

// A OneDrive read under the rule that takes its select as select also takes
// expand, and an expanded relation comes back whole: children expanded bring
// each child's @microsoft.graph.downloadUrl, even when the select leaves the
// parent's link out. So such a call still asks on every call, for each of the
// rule's tools that takes expand.
func TestAOneDriveSelectReadThatExpandsChildrenAsks(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select": "id,name", "expand": "children"}},
		{"ONE_DRIVE_LIST_ALL_DRIVE_ITEMS", map[string]any{"drive_id": "b!x", "select": "id,name", "expand": "children"}},
		{"ONE_DRIVE_LIST_ROOT_DRIVE_CHANGES", map[string]any{"select": "id,name", "expand": "children"}},
		{"ONE_DRIVE_LIST_SITE_ITEMS_DELTA", map[string]any{"site_id": "s", "select": "id,name", "expand": "children"}},
		{"ONE_DRIVE_SEARCH_ITEMS", map[string]any{"q": "plan", "select": "id,name", "expand": "children"}},
		{"ONE_DRIVE_ONEDRIVE_FIND_FOLDER", map[string]any{"name": "Invoices", "select": "id,name", "expand": "children"}},
	} {
		tool := realTool{"one-drive", c.name, "may answer its children's no-sign-in download links"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("one-drive %s %v: class %v, ask %v: expanded children carry their download links", c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}
