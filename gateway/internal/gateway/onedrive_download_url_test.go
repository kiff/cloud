package gateway

import "testing"

// OneDrive's item reads take a select, and a driveItem's
// @microsoft.graph.downloadUrl is "a URL that can be used to download this
// file's content. Authentication isn't required with this URL" (Microsoft
// Graph's driveItem reference); selecting it is how Microsoft says to get
// it (driveitem-get-content). A read that asks for it answers a link
// anyone holding it can use, with no sign-in, for about an hour: the
// one-drive table's own rule makes that hands_out link, irreversible, and
// asked on every call.
func TestAOneDriveReadThatSelectsTheDownloadURLAsksEveryCall(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "select_fields": "id,name,@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_GET_ITEM_BY_PATH", map[string]any{"item_path": "Documents/plan.xlsx", "select_fields": "@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select": "name,@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_GET_DRIVE_ITEM_BY_SHARING_URL", map[string]any{"sharing_url": "https://1drv.ms/x", "select_fields": "content.downloadUrl"}},
		{"ONE_DRIVE_LIST_ALL_DRIVE_ITEMS", map[string]any{"drive_id": "b!x", "select": []any{"name", "@Microsoft.Graph.DOWNLOADURL"}}},
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "expand_relations": "children($select=name,@microsoft.graph.downloadUrl)"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "Select": "@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "$select": "id,@microsoft.graph.downloadUrl"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "$expand": "children($select=@microsoft.graph.downloadUrl)"}},
	} {
		tool := realTool{"one-drive", c.name, "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s %v: a Card's count answers it (%s=%v, ask %v)", c.name, c.args, ClassParam, p[ClassParam], p[OwnerAskParam])
		}
		if p[ClassParam] != string(ClassIrreversible) || p[ClassByParam] != nil {
			t.Errorf("%s %v: class %v by %v, want irreversible on review", c.name, c.args, p[ClassParam], p[ClassByParam])
		}
	}
}

// Every other OneDrive read keeps its class and its count: no select, a
// select of other fields, or an argument the rule doesn't name, even one
// whose value says downloadUrl (a file named so).
func TestAOneDriveReadWithoutTheDownloadURLKeepsItsCount(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC"}},
		{"ONE_DRIVE_GET_ITEM", map[string]any{"item_id": "01ABC", "select_fields": "id,name,size,webUrl"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select": []any{"name", "size"}}},
		{"ONE_DRIVE_GET_ITEM_BY_PATH", map[string]any{"item_path": "Documents/downloadUrl.txt"}},
		{"ONE_DRIVE_LIST_FOLDER_CHILDREN", map[string]any{"folder_item_id": "01ABC", "select": nil}},
	} {
		tool := realTool{"one-drive", c.name, "a plain read"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) || p[OwnerAskParam] != nil || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s %v: class %v, ask %v: want a read a Card counts", c.name, c.args, p[ClassParam], p[OwnerAskParam])
		}
	}
}

// A select KIFF can't read as text or a list of text (an object, a number,
// a list holding one) is read as asking for the link: unknown is closed.
func TestAOneDriveSelectKIFFCantReadAsksEveryCall(t *testing.T) {
	for _, v := range []any{
		map[string]any{"fields": "@microsoft.graph.downloadUrl"},
		[]any{"name", map[string]any{"f": "x"}},
		float64(1),
		true,
	} {
		tool := realTool{"one-drive", "ONE_DRIVE_GET_ITEM", "a select KIFF can't read"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"item_id": "01ABC", "select_fields": v})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("select_fields %#v: a Card's count answers it: %v", v, p)
		}
	}
}

// The rule is OneDrive's own: another app's argument named select, naming
// downloadUrl, is classed by its own rules.
func TestTheDownloadURLRuleIsOneDrivesOwn(t *testing.T) {
	tool := realTool{"google-drive", "GOOGLEDRIVE_LIST_FILES", "another app's read"}.managed()
	tool.ReadOnly = true
	p, err := tool.params(map[string]any{"select": "downloadUrl"})
	if err != nil {
		t.Fatal(err)
	}
	if p[OwnerAskParam] != nil {
		t.Errorf("another app's select asks every call: %v", p)
	}
}

// The loader takes a hands_out_when rule only whole: arguments and names,
// none empty, a credential or a link, and the reviewer's why.
func TestAHandsOutWhenRuleThatIsntOneFailsTheLoad(t *testing.T) {
	ok := handsOutWhen{Arguments: []string{"select"}, Names: []string{"downloadurl"}, HandsOut: HandsOutLink, Why: "a bearer link"}
	if !ok.holds() {
		t.Fatal("a whole rule doesn't hold")
	}
	for name, w := range map[string]handsOutWhen{
		"no arguments": {Names: ok.Names, HandsOut: ok.HandsOut, Why: ok.Why},
		"no names":     {Arguments: ok.Arguments, HandsOut: ok.HandsOut, Why: ok.Why},
		"empty name":   {Arguments: ok.Arguments, Names: []string{""}, HandsOut: ok.HandsOut, Why: ok.Why},
		"no hands_out": {Arguments: ok.Arguments, Names: ok.Names, Why: ok.Why},
		"a url":        {Arguments: ok.Arguments, Names: ok.Names, HandsOut: "url", Why: ok.Why},
		"no why":       {Arguments: ok.Arguments, Names: ok.Names, HandsOut: ok.HandsOut, Why: " "},
	} {
		if w.holds() {
			t.Errorf("%s: holds", name)
		}
	}
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
}
