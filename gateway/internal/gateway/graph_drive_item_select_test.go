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

// A Teams read outside every hands_out_unless list is held by hands_out_when
// alone: a select naming downloadUrl, under any key that rule lists, asks;
// the same read without it stays a read.
func TestATeamsReadOutsideTheListAsksWhenItsSelectNamesTheLink(t *testing.T) {
	for _, c := range []struct {
		args map[string]any
		asks bool
	}{
		{map[string]any{"group_id": "g", "select": "id,@microsoft.graph.downloadUrl"}, true},
		{map[string]any{"group_id": "g", "expand": "root($select=downloadUrl)"}, true},
		{map[string]any{"group_id": "g", "select": "id,name"}, false},
		{map[string]any{"group_id": "g"}, false},
	} {
		tool := realTool{"microsoft-teams", "MICROSOFT_TEAMS_GET_GROUP_DRIVE", "reads a group's drive"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) != c.asks {
			t.Errorf("MICROSOFT_TEAMS_GET_GROUP_DRIVE %v: asks every call %v, want %v", c.args, asksEveryCall(p), c.asks)
		}
	}
}

// OneDrive's reads that take no select always hand out the link, with or
// without one sent; and a read that takes select doesn't count a
// select_fields key, the name its neighbours take.
func TestAOneDriveReadWithNoSelectOrAnotherToolsSelectAsks(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_GET_FOLLOWED_ITEM", map[string]any{"drive_id": "b!x", "drive_item_id": "01ABC"}},
		{"ONE_DRIVE_GET_FOLLOWED_ITEM", map[string]any{"drive_id": "b!x", "drive_item_id": "01ABC", "select_fields": "id"}},
		{"ONE_DRIVE_ONEDRIVE_FIND_FILE", map[string]any{"name": "plan.xlsx"}},
		{"ONE_DRIVE_ONEDRIVE_FIND_FILE", map[string]any{"name": "plan.xlsx", "select": "id,name"}},
		{"ONE_DRIVE_GET_SHARE", map[string]any{"share_id_or_encoded_sharing_url": "u!x", "select": "id"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select_fields": "id,name"}},
		{"ONE_DRIVE_SEARCH_DRIVE_ITEMS", map[string]any{"query": "plan", "select": "id,name"}},
	} {
		tool := realTool{"one-drive", c.name, "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("one-drive %s %v: class %v, ask %v: its answer can carry a no-sign-in download link", c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// Each OneDrive read under a hands_out_unless rule asks with no select at
// all: the plain read's answer carries the link.
func TestEachOneDriveItemReadWithNoSelectAsks(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_GET_ROOT", map[string]any{}},
		{"ONE_DRIVE_GET_SPECIAL_FOLDER", map[string]any{"special_folder_name": "documents"}},
		{"ONE_DRIVE_LIST_SHARED_DRIVE_ITEM_CHILDREN", map[string]any{"sharing_url": "https://example.test/s/x"}},
		{"ONE_DRIVE_TRACK_FOLDER_CHANGES", map[string]any{"folder_id": "01ABC"}},
		{"ONE_DRIVE_LIST_ALL_DRIVE_ITEMS", map[string]any{"drive_id": "b!x"}},
		{"ONE_DRIVE_LIST_ROOT_DRIVE_CHANGES", map[string]any{}},
		{"ONE_DRIVE_LIST_SITE_ITEMS_DELTA", map[string]any{"site_id": "s"}},
		{"ONE_DRIVE_ONEDRIVE_FIND_FOLDER", map[string]any{"name": "Invoices"}},
		{"ONE_DRIVE_ONEDRIVE_LIST_ITEMS", map[string]any{}},
		{"ONE_DRIVE_LIST_ONEDRIVE_SHARED_ITEMS", map[string]any{}},
	} {
		tool := realTool{"one-drive", c.name, "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("one-drive %s %v: class %v, ask %v: its plain answer carries a no-sign-in download link", c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// Excel's shared-workbook read answers the driveItem a sharing link points
// to, and takes a select: with none, or one naming the link, it asks on
// every call; with a select that leaves the link out, no link comes back,
// so it keeps the class its rule gives it and a Card's count holds it.
func TestExcelsSharedWorkbookReadAsksEachCallUnlessItsSelectLeavesTheLinkOut(t *testing.T) {
	for _, c := range []struct {
		args map[string]any
		asks bool
	}{
		{map[string]any{"share": "u!x"}, true},
		{map[string]any{"share": "u!x", "select": "id,@microsoft.graph.downloadUrl"}, true},
		{map[string]any{"share": "u!x", "select": "id,name"}, false},
	} {
		tool := realTool{"excel", "EXCEL_RESOLVE_SHARED_WORKBOOK", "resolves a shared workbook"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if each := p[OwnerAskParam] == OwnerAskEachCall; each != c.asks {
			t.Errorf("EXCEL_RESOLVE_SHARED_WORKBOOK %v: asks on each call %v, want %v (class %v)", c.args, each, c.asks, p[ClassParam])
		}
	}
}

// A read outside every list is held by its app's hands_out_when alone: a
// select or fields naming downloadUrl asks. Excel's Microsoft 365 search
// with fields, OneDrive's drive read with select_fields, and an Outlook
// attachment list with select.
func TestAReadOutsideTheListsAsksWhenItsSelectNamesTheLink(t *testing.T) {
	for _, c := range []struct {
		app, name string
		args      map[string]any
	}{
		{"excel", "EXCEL_SEARCH_MICROSOFT_365_CONTENT", map[string]any{"query": "plan", "fields": []any{"name", "downloadUrl"}}},
		{"one-drive", "ONE_DRIVE_GET_DRIVE", map[string]any{"drive_id": "b!x", "select_fields": "id,root,@microsoft.graph.downloadUrl"}},
		{"outlook", "OUTLOOK_LIST_EVENT_ATTACHMENTS", map[string]any{"event_id": "e", "select": "name,@microsoft.graph.downloadUrl"}},
	} {
		tool := realTool{c.app, c.name, "reads"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s %s %v: class %v, ask %v: a select naming the link answers it", c.app, c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// OneDrive's shared-children read takes expand_fields: expanded children
// come back with their download links, so a call that expands them asks on
// every call, even with a select that leaves the link out.
func TestOneDrivesSharedChildrenReadThatExpandsAsksEachCall(t *testing.T) {
	tool := realTool{"one-drive", "ONE_DRIVE_LIST_SHARED_DRIVE_ITEM_CHILDREN", "lists a shared folder's children"}.managed()
	tool.ReadOnly = true
	p, err := tool.params(map[string]any{"sharing_url": "https://example.test/s/x", "select_fields": "id,name", "expand_fields": "children"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != OwnerAskEachCall {
		t.Errorf("ONE_DRIVE_LIST_SHARED_DRIVE_ITEM_CHILDREN with expand_fields: class %v, ask %v: expanded children carry their download links", p[ClassParam], p[OwnerAskParam])
	}
}
