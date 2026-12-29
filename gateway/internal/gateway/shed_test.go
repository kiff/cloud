package gateway

import (
	"encoding/json"
	"io/fs"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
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

// bookingTool is an event's as a taf that books has it: its connection fixes whose calendar, and that nobody is told.
func bookingTool() Tool {
	x := eventTool()
	x.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"start_datetime":{"type":"string"},"calendar_id":{"type":"string"},"send_updates":{"type":"string"}}}`)
	x.FixedArgs = json.RawMessage(`{"calendar_id":"primary","send_updates":"none"}`)
	return x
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
		"in the person's own calendar":    {eventTool, map[string]any{"summary": "Piano", "calendar_id": "primary"}, true},
		"with nobody told of it":          {eventTool, map[string]any{"summary": "Piano", "send_updates": "none", "create_meeting_room": false}, true},
		"with everybody told of it":       {eventTool, map[string]any{"summary": "Piano", "send_updates": "all"}, false},
		"a value close to a harmless one": {eventTool, map[string]any{"summary": "Piano", "calendar_id": []any{"primary"}}, false},
		"a yes or no as a word":           {eventTool, map[string]any{"summary": "Piano", "create_meeting_room": "false"}, false},
		"the connection's own calendar":   {bookingTool, map[string]any{"summary": "Piano"}, true},
		"a calendar it shares":            {func() Tool { x := bookingTool(); x.FixedArgs = json.RawMessage(`{"calendar_id":"team"}`); return x }, map[string]any{"summary": "Piano"}, false},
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
		if w := tool.WorstClass(); name != "the connection's own calendar" && w.rank() < ClassIrreversible.rank() { // that one takes nothing else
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
	shared := bookingTool()
	shared.FixedArgs = json.RawMessage(`{"calendar_id":"team","send_updates":"none"}`)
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
		"a booking":                       {bookingTool(), ClassWrite, false, HandsOutNone, `[{"fact":"plain"}]`},
		"a booking in a shared calendar":  {shared, ClassIrreversible, false, HandsOutSome, `[{"fact":"outside"}]`},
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
	// Since when KIFF can tell is said with the calls it's true of, and with no other.
	since := time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC)
	told := eventTool()
	told.PlainSince = since
	for name, c := range map[string]struct {
		args map[string]any
		said bool
	}{"a plain event": {map[string]any{"summary": "Piano"}, true}, "one with a guest": {map[string]any{"summary": "Piano", "attendees": []any{"a"}}, false}} {
		if p, err := told.params(c.args); err != nil || (p[contract.ParamPlainSince] == since.Format(time.RFC3339Nano)) != c.said {
			t.Errorf("%s: since %v, %v", name, p[contract.ParamPlainSince], err)
		}
	}
	if p, _ := eventTool().params(map[string]any{"summary": "Piano"}); p[contract.ParamPlainSince] != nil {
		t.Errorf("KIFF always could, and says since %v", p[contract.ParamPlainSince])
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

// Whoever asks for such a tool is told what it may leave out: with those arguments alone it's a plain change, which asks
// nobody. Asked for so, KIFF says nothing more of it, and nothing of a tool where the rest wouldn't make it one.
func TestAToolSaysWhatItRunsWithAlone(t *testing.T) {
	const open, titled = `{"type":"object","properties":{"title":{"type":"string"},"folder_id":{"type":"string"}}}`,
		`{"type":"object","additionalProperties":false,"properties":{"title":{"type":"string"}}}`
	sheet := func(schema string) ClassifyTool {
		return ClassifyTool{VendorTool: "GOOGLESHEETS_CREATE_GOOGLE_SHEET1", App: "googlesheets", InputSchema: json.RawMessage(schema)}
	}
	destructive, money := sheet(open), sheet(open)
	destructive.DestructiveHint, money.Money = true, true
	for name, c := range map[string]struct {
		tool  ClassifyTool
		with  []string
		class Class
	}{
		"a sheet, in a folder or not": {sheet(open), []string{"title"}, ClassIrreversible},
		"asked for with its title":    {sheet(titled), nil, ClassWrite},
		"an event, its guests left out": {ClassifyTool{VendorTool: "GOOGLECALENDAR_CREATE_EVENT", App: "googlecalendar", InputSchema: json.RawMessage(eventIn)},
			[]string{"summary", "start_datetime", "end_datetime"}, ClassIrreversible},
		"marked destructive":       {destructive, nil, ClassIrreversible},
		"moves money":              {money, nil, ClassMoney},
		"a tool no row says it of": {ClassifyTool{VendorTool: "GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", App: "googlesheets", InputSchema: json.RawMessage(open)}, nil, ClassDelete},
	} {
		// As the connection asks for it once it takes no other argument than KIFF was shown.
		x := c.tool.tool()
		x.VendorArgs = true
		if got := classifyOK(t, c.tool).Tools[0].RunsWith; !slices.Equal(got, c.with) || x.Class() != c.class {
			t.Errorf("%s: runs with %v, want %v; %s, want %s", name, got, c.with, x.Class(), c.class)
		}
	}
}

// Invariant: what a relay may fix beside what's kept is what KIFF's own row says does no harm, at that very value
// Category: authority
// Attack: a value beside the harmless one, a harmless one of another type, an argument that a row always lets pass, a tool with no row
// Refused: each
func TestAFixedValueIsHarmlessOnlyByTheRow(t *testing.T) {
	event := Tool{App: "googlecalendar", VendorTool: "GOOGLECALENDAR_CREATE_EVENT"}
	for args, want := range map[string]bool{
		`{"create_meeting_room":false}`:                                      true,
		`{"create_meeting_room":false,"send_updates":"none"}`:                true,
		`{"create_meeting_room":true}`:                                       false,
		`{"create_meeting_room":"false"}`:                                    false,
		`{"send_updates":"all"}`:                                             false,
		`{"create_meeting_room":false,"attendees":["ana@customer.example"]}`: false,
		`{"summary":"x"}`:                                                    false,
		`{}`:                                                                 false,
		`[]`:                                                                 false,
	} {
		if got := event.HarmlessAt(json.RawMessage(args)); got != want {
			t.Errorf("%s: %v, want %v", args, got, want)
		}
		if (Tool{App: "acme", VendorTool: "ACME_ADD"}).HarmlessAt(json.RawMessage(args)) {
			t.Errorf("%s: on a tool with no row", args)
		}
	}
}
