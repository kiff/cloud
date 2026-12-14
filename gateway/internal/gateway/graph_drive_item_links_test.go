package gateway

import "testing"

// Microsoft Teams, Excel and Outlook each serve Microsoft Graph's driveItem
// reads under their own names. A driveItem carries
// @microsoft.graph.downloadUrl, "a URL that can be used to download this
// file's content. Authentication isn't required with this URL" (Graph's
// driveItem reference), good for about an hour. one-drive's table holds the
// same reads (hands_out_when on a select naming it, hands_out_unless for the
// item reads); these twins are plain reads with no such rule, so a Card's
// count answers a no-sign-in link to a private file. Each must ask on every
// call, with no select and with a select that names the link.
func driveItemReadsAskEveryCall(t *testing.T, app string, cases []struct {
	name string
	args map[string]any
}) {
	t.Helper()
	for _, c := range cases {
		for _, readOnly := range []bool{false, true} {
			tool := realTool{app, c.name, "answers a no-sign-in download link"}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s %s %v (readOnly %v): class %v, ask %v: a Card's count answers a no-sign-in download link", app, c.name, c.args, readOnly, p[ClassParam], p[OwnerAskParam])
			}
		}
	}
}

func TestATeamsDriveItemReadAsksEveryCall(t *testing.T) {
	sel := "id,name,@microsoft.graph.downloadUrl"
	driveItemReadsAskEveryCall(t, "microsoft-teams", []struct {
		name string
		args map[string]any
	}{
		{"MICROSOFT_TEAMS_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC"}},
		{"MICROSOFT_TEAMS_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": sel}},
		{"MICROSOFT_TEAMS_GET_DRIVE_ITEM_BY_PATH", map[string]any{"drive_id": "b!x", "item_path": "General/plan.xlsx"}},
		{"MICROSOFT_TEAMS_GET_DRIVE_ITEM_BY_PATH", map[string]any{"drive_id": "b!x", "item_path": "General/plan.xlsx", "select": sel}},
		{"MICROSOFT_TEAMS_GET_SITE_DRIVE_ITEM", map[string]any{"site_id": "s", "item_id": "01ABC"}},
		{"MICROSOFT_TEAMS_GET_SITE_DRIVE_ITEM", map[string]any{"site_id": "s", "item_id": "01ABC", "select": sel}},
		{"MICROSOFT_TEAMS_LIST_DRIVE_FOLDER_CHILDREN", map[string]any{"drive_id": "b!x", "item_path": "General"}},
		{"MICROSOFT_TEAMS_LIST_DRIVE_ITEM_CHILDREN", map[string]any{"drive_id": "b!x", "item_id": "01ABC"}},
		{"MICROSOFT_TEAMS_LIST_DRIVE_ITEM_CHILDREN", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": sel}},
		{"MICROSOFT_TEAMS_LIST_GROUP_DRIVE_ITEM_CHILDREN", map[string]any{"group_id": "g", "item_id": "root"}},
		{"MICROSOFT_TEAMS_LIST_DRIVE_ROOT_CHANGES", map[string]any{"drive_id": "b!x"}},
		{"MICROSOFT_TEAMS_LIST_DRIVE_ROOT_CHANGES", map[string]any{"drive_id": "b!x", "select": sel}},
	})
}

func TestAnExcelDriveItemReadAsksEveryCall(t *testing.T) {
	driveItemReadsAskEveryCall(t, "excel", []struct {
		name string
		args map[string]any
	}{
		{"EXCEL_GET_DRIVE_ITEM", map[string]any{"item_id": "01ABC"}},
		{"EXCEL_GET_DRIVE_ITEM", map[string]any{"item_id": "01ABC", "select": "id,@microsoft.graph.downloadUrl"}},
		{"EXCEL_LIST_DRIVE_ITEM_CHILDREN", map[string]any{"drive_id": "b!x", "item_id": "01ABC"}},
		{"EXCEL_LIST_DRIVE_ITEM_VERSIONS", map[string]any{"item_id": "01ABC"}},
		{"EXCEL_LIST_FILES", map[string]any{"path": "Documents"}},
	})
}

func TestAnOutlookDriveItemReadAsksEveryCall(t *testing.T) {
	driveItemReadsAskEveryCall(t, "outlook", []struct {
		name string
		args map[string]any
	}{
		{"OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC"}},
		{"OUTLOOK_GET_DRIVE_ITEM", map[string]any{"drive_id": "b!x", "item_id": "01ABC", "select": "@microsoft.graph.downloadUrl"}},
	})
}

// The same Graph driveItem answers outside the twelve: a channel's files
// folder (Teams' GET_FILES_FOLDER, with no select, with children expanded,
// and with a select naming the link, which only hands_out_when decides) and
// Excel's drive search (ONE_DRIVE_SEARCH_ITEMS' twin, which takes no select).
func TestATeamsFilesFolderOrExcelSearchReadAsksEveryCall(t *testing.T) {
	driveItemReadsAskEveryCall(t, "microsoft-teams", []struct {
		name string
		args map[string]any
	}{
		{"MICROSOFT_TEAMS_GET_FILES_FOLDER", map[string]any{"group_id": "g", "channel_id": "c"}},
		{"MICROSOFT_TEAMS_GET_FILES_FOLDER", map[string]any{"group_id": "g", "channel_id": "c", "expand": "children"}},
		{"MICROSOFT_TEAMS_GET_FILES_FOLDER", map[string]any{"group_id": "g", "channel_id": "c", "select": "id,@microsoft.graph.downloadUrl"}},
	})
	driveItemReadsAskEveryCall(t, "excel", []struct {
		name string
		args map[string]any
	}{
		{"EXCEL_SEARCH_FILES", map[string]any{"query": "roster.xlsx"}},
	})
}
