package gateway

import "testing"

// A drive-item read under Teams, Excel or Outlook whose own select leaves
// downloadUrl out, with nothing expanded, answers no link: it stays the read
// it is. Sending children back whole (expand, or Teams' include_children)
// brings each child's link with it, so that call asks again.
func TestAGraphDriveItemReadThatSelectsNoLinkStaysARead(t *testing.T) {
	quiet := []struct {
		app, name string
		args      map[string]any
	}{
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "id,name,size"}},
		{"microsoft-teams", "MICROSOFT_TEAMS_LIST_DRIVE_ITEM_CHILDREN", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": []any{"id", "name"}}},
		{"excel", "EXCEL_GET_DRIVE_ITEM", map[string]any{"item_id": "01ABC", "select": "id,name"}},
		{"outlook", "OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "id,name"}},
	}
	for _, c := range quiet {
		tool := realTool{c.app, c.name, "reads a drive item's details"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) {
			t.Errorf("%s %s %v: asks every call, but its select leaves downloadUrl out", c.app, c.name, c.args)
		}
	}
	loud := []struct {
		app, name string
		args      map[string]any
	}{
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "id,name", "include_children": true}},
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_DRIVE_ITEM_BY_PATH", map[string]any{"drive_id": "b!x", "item_path": "General", "select": "id,name", "expand": "children"}},
		{"excel", "EXCEL_GET_DRIVE_ITEM", map[string]any{"item_id": "01ABC", "select": "id,name", "expand": "children"}},
		{"outlook", "OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "id,name", "expand": "children"}},
		{"outlook", "OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "*"}},
		{"outlook", "OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": " , "}},
	}
	for _, c := range loud {
		tool := realTool{c.app, c.name, "reads a drive item's details"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s %s %v: class %v, ask %v: its answer can carry a no-sign-in download link", c.app, c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}
