package gateway

import (
	"encoding/json"
	"io/fs"
	"slices"
	"testing"
)

const (
	sheetIn = `{"type":"object","additionalProperties":false,"properties":{"title":{"type":"string"},"folder_id":{"type":"string"}}}`
	eventIn = `{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"start_datetime":{"type":"string"},"end_datetime":{"type":"string"},"attendees":{"type":"array"}}}`
	// An event as its app answers it: a call's link, and a password beside it.
	eventOut = `{"type":"object","properties":{"summary":{"type":"string"},"entryPoints":{"type":"array","items":{"type":"object","properties":{"uri":{"type":"string"},"password":{"type":"string"}}}}}}`
)

func sheetTool() Tool {
	return Tool{Name: "make_sheet", App: "googlesheets", VendorTool: "GOOGLESHEETS_CREATE_GOOGLE_SHEET1", VendorArgs: true, IdempotencyArg: "op", InputSchema: json.RawMessage(sheetIn)}
}

func eventTool() Tool {
	return Tool{Name: "add_event", App: "googlecalendar", VendorTool: "GOOGLECALENDAR_CREATE_EVENT", VendorArgs: true, InputSchema: json.RawMessage(eventIn), OutputSchema: json.RawMessage(eventOut)}
}

// Invariant: a call is held for the argument that reaches somebody or lets somebody in, on the calls that send it, and wherever KIFF can't tell
// Category: authority
// Attack: an event's guests, or a shared folder, arrive under another spelling, as an argument nobody read, in a wrapper, fixed by the connection, or under a name the connection renamed
// Refused: only a call whose every argument is one the reviewed row names harmless runs as a plain change
func TestACallIsHeldForWhatItSends(t *testing.T) {
	for name, c := range map[string]struct {
		tool  func() Tool
		args  map[string]any
		plain bool
	}{
		"a sheet in no folder":            {sheetTool, map[string]any{"title": "Quotes"}, true},
		"KIFF's own arguments":            {sheetTool, map[string]any{"title": "Quotes", "op": "op-1", AboutArg: "a", ReasonArg: "b"}, true},
		"a sheet with no name":            {sheetTool, map[string]any{}, true},
		"in a folder":                     {sheetTool, map[string]any{"title": "Quotes", "folder_id": "f"}, false},
		"a folder with nothing in it":     {sheetTool, map[string]any{"title": "Quotes", "folder_id": nil}, false},
		"another spelling":                {sheetTool, map[string]any{"title": "Quotes", "Folder_ID": "f"}, false},
		"a name's other spelling":         {sheetTool, map[string]any{"Title": "Quotes"}, false},
		"an argument nobody read":         {sheetTool, map[string]any{"title": "Quotes", "parents": []any{"f"}}, false},
		"in a wrapper":                    {sheetTool, map[string]any{"body": map[string]any{"folder_id": "f"}}, false},
		"an event with no guest":          {eventTool, map[string]any{"summary": "Piano", "start_datetime": "2027-01-06T17:00:00", "end_datetime": "2027-01-06T17:30:00"}, true},
		"an event with a guest":           {eventTool, map[string]any{"summary": "Piano", "attendees": []any{"ana@example.com"}}, false},
		"an event in another's calendar":  {eventTool, map[string]any{"summary": "Piano", "calendar_id": "c"}, false},
		"an event that asks for a call":   {eventTool, map[string]any{"summary": "Piano", "create_meeting_room": true}, false},
		"the connection renames or fixes": {func() Tool { x := sheetTool(); x.VendorArgs = false; return x }, map[string]any{"title": "Quotes"}, false},
		"the connection's own folder":     {func() Tool { x := sheetTool(); x.FixedArgs = json.RawMessage(`{"folder_id":"f"}`); return x }, map[string]any{"title": "Quotes"}, false},
		"its relay sets something":        {func() Tool { x := sheetTool(); x.VendorPins = []VendorPin{{Path: "folder_id", Value: "f"}}; return x }, map[string]any{"title": "Quotes"}, false},
		"marked destructive":              {func() Tool { x := sheetTool(); x.DestructiveHint = true; return x }, map[string]any{"title": "Quotes"}, false},
		"moves money":                     {func() Tool { x := sheetTool(); x.Money = true; return x }, map[string]any{"title": "Quotes"}, false},
		"another app's tool":              {func() Tool { x := sheetTool(); x.App = "acme"; return x }, map[string]any{"title": "Quotes"}, false},
		"held on every call by its owner": {func() Tool { x := sheetTool(); x.AskEachCall = true; return x }, map[string]any{"title": "Quotes"}, false},
	} {
		tool := c.tool()
		class, _ := tool.CallClass(c.args)
		if plain := class == ClassWrite && tool.ownerAskOn(c.args) == ""; plain != c.plain {
			t.Errorf("%s: %s, asks %q, want a plain change: %v", name, class, tool.ownerAskOn(c.args), c.plain)
		}
		// A call that goes by what it sends says so, so nothing that lets somebody in comes back with it.
		if p, err := tool.params(c.args); err != nil || (p[EachCallWhyParam] == EachCallWhyPlain) != c.plain {
			t.Errorf("%s: sent to KIFF as %v (%v), want plain: %v", name, p[EachCallWhyParam], err, c.plain)
		}
		if w := tool.WorstClass(); w.rank() < ClassIrreversible.rank() {
			t.Errorf("%s: the tool is listed %s", name, w)
		}
	}
}

// What KIFF keeps and lists of such a tool says what each kind of call gets; one that can't send the argument at all is a plain change.
func TestAToolSaysWhichOfItsCallsAreHeld(t *testing.T) {
	folderless := sheetTool()
	folderless.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"title":{"type":"string"},"op":{"type":"string"}}}`)
	open := folderless
	open.InputSchema = json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}}}`)
	renames := sheetTool()
	renames.VendorArgs = false
	guestless := eventTool()
	guestless.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"start_datetime":{"type":"string"}}}`)
	for name, c := range map[string]struct {
		tool     Tool
		class    Class
		sheds    bool
		handsOut string
		does     string
	}{
		"a sheet, in a folder or not":     {sheetTool(), ClassIrreversible, true, HandsOutNone, `[{"fact":"lets_in","by":["folder_id"]}]`},
		"a sheet, never in one":           {folderless, ClassWrite, false, HandsOutNone, `[{"fact":"plain"}]`},
		"a schema that takes more":        {open, ClassIrreversible, true, HandsOutNone, `[{"fact":"lets_in"}]`},
		"arguments that aren't its app's": {renames, ClassIrreversible, false, HandsOutNone, `[{"fact":"lets_in"}]`},
		"an event":                        {eventTool(), ClassIrreversible, true, HandsOutSome, `[{"fact":"outside","by":["attendees"]}]`},
		"an event that takes no guest":    {guestless, ClassWrite, false, HandsOutNone, `[{"fact":"plain"}]`},
	} {
		r := c.tool.ClassRecord()
		if r.Class != string(c.class) || r.Sheds != c.sheds || r.HandsOut != c.handsOut {
			t.Errorf("%s: %s, sheds %v, hands out %s", name, r.Class, r.Sheds, r.HandsOut)
		}
		if got, _ := json.Marshal(c.tool.does()); string(got) != c.does {
			t.Errorf("%s: listed %s", name, got)
		}
	}
	if d := (Tool{Name: "x", App: "acme"}).does(); d != nil {
		t.Errorf("no row, and it says %v", d)
	}
}

// Each row that lets a call through by its arguments names only ones its app was read to take as harmless, and says what the held ones do.
func TestEveryRowThatShedsIsOneThatWasRead(t *testing.T) {
	want := map[string]int{"googlecalendar": 1, "googlesheets": 1, "googlesuper": 2, "outlook": 1}
	carriers := []string{"attendees", "attendees_info", "calendar_id", "calendarId", "create_meeting_room", "is_online_meeting", "folder_id", "folder_name", "send_updates", "recurrence"}
	files, _ := fs.Glob(classFiles, "classes/*.json")
	got := map[string]int{}
	for _, f := range files {
		b, _ := fs.ReadFile(classFiles, f)
		var table struct {
			App   string `json:"app"`
			Tools []struct {
				Name string   `json:"name"`
				Only []string `json:"unless_only"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(b, &table); err != nil {
			t.Fatal(err)
		}
		for _, row := range table.Tools {
			if row.Only == nil {
				continue
			}
			got[table.App]++
			for _, a := range row.Only {
				if slices.Contains(carriers, a) {
					t.Errorf("%s: %s is called harmless", row.Name, a)
				}
			}
		}
	}
	for app, n := range want {
		if got[app] != n {
			t.Errorf("%s: %d rows, want %d", app, got[app], n)
		}
	}
	if len(got) != len(want) {
		t.Errorf("rows in %v, want %v", got, want)
	}
	for name, c := range map[string]struct {
		does  string
		class Class
		only  []string
	}{
		"none named":           {"lets_in", ClassIrreversible, []string{}},
		"a star":               {"lets_in", ClassIrreversible, []string{"*"}},
		"one twice":            {"lets_in", ClassIrreversible, []string{"title", "title"}},
		"a removal":            {"takes_out", ClassDelete, []string{"title"}},
		"money":                {"money", ClassMoney, []string{"title"}},
		"held for what's read": {"held", ClassIrreversible, []string{"title"}},
	} {
		if shedHolds(c.does, c.class, c.only) {
			t.Errorf("%s: taken", name)
		}
	}
}
