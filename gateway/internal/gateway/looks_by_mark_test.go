package gateway

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Invariant: a look goes by its app's own mark where nothing but a word in its name held it, on any app
// Category: authority
// Attack: a tool named "get" with no mark, or a marked one that sends, deletes, moves money, writes to an address, answers a key or
// can run whatever it's given, goes as a look
// Refused: none of them has a digest that a Card could name as a look; a noun in a marked look's name takes none away
func TestWhichLooksGoByTheirAppsMark(t *testing.T) {
	look := func(app, name, props string, as ...func(*Tool)) Tool {
		x := realTool{app, name, ""}.managed()
		x.InputSchema, x.ReadOnly = json.RawMessage(`{"type":"object","properties":{`+props+`}}`), true
		for _, f := range as {
			f(&x)
		}
		return x
	}
	const top = `"top":{"type":"integer"}`
	for name, c := range map[string]struct {
		tool Tool
		look bool
	}{
		"a noun in its name":                 {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top), true},
		"another noun, another app":          {look("studiotime", "STUDIOTIME_GET_TEAM_CALENDAR", top), true},
		"a verb nobody knows":                {look("studiotime", "STUDIOTIME_PEEK_ROOMS", top), true},
		"a word for a state":                 {look("acmecrm", "ACMECRM_LIST_ORDER_STATUSES", top), true},
		"no mark":                            {look("acmenotes", "ACMENOTES_GET_USER_NOTEBOOKS", top, func(x *Tool) { x.ReadOnly = false }), false},
		"destructive, by its app":            {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top, func(x *Tool) { x.DestructiveHint = true }), false},
		"money, by its connection":           {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top, func(x *Tool) { x.Money = true }), false},
		"an amount":                          {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top, func(x *Tool) { x.AmountArg = "amount" }), false},
		"a word for money":                   {look("acmecrm", "ACMECRM_LIST_USER_PAYMENTS", top), false},
		"an address":                         {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", `"to":{"type":"string"}`), false},
		"a send":                             {look("acmecrm", "ACMECRM_SEND_USER_NOTE", top), false},
		"a delete":                           {look("acmecrm", "ACMECRM_DELETE_USER_NOTE", top), false},
		"a change":                           {look("acmecrm", "ACMECRM_CREATE_USER_NOTE", top), false},
		"a change after a verb nobody knows": {look("acmecrm", "ACMECRM_BATCH_UPDATE_USERS", top), false},
		"a key, by its name":                 {look("acmecrm", "ACMECRM_LIST_USER_API_KEYS", top), false},
		"a way in, by its name":              {look("acmecrm", "ACMECRM_GET_USER_SHARE_LINK", top), false},
		"a key in its answer": {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top, func(x *Tool) {
			x.OutputSchema = json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
		}), false},
		"runs what it's given":     {look("acmecrm", "ACMECRM_QUERY_USERS", `"graphql_query":{"type":"string"}`), false},
		"a row of ours":            {look("quickbooks", "QUICKBOOKS_QUERY_INVOICES", top), false},
		"nothing of what it takes": {look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top, func(x *Tool) { x.InputSchema = nil }), false},
	} {
		r := c.tool.ClassRecord()
		if got := r.SaidOf != "" && r.Floor == string(ClassRead) && r.Class != string(ClassRead); got != c.look {
			t.Errorf("%s: a look by its app's mark %v, want %v (%s, floor %s)", name, got, c.look, r.Class, r.Floor)
		}
	}
	books := look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top+`,"over":{"type":"string"}`)
	for name, c := range map[string]struct {
		args map[string]any
		sent bool
	}{"a look": {map[string]any{"top": json.Number("5")}, true}, "one with a sum": {map[string]any{"over": "€50"}, false}} {
		p, err := books.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		// Whatever its Card says, a call is held to its own class where it names no tool.
		if sent := p[SaidOfParam] != nil; sent != c.sent || (p[ClassByParam] == ClassByName) != c.sent || p[ClassFloorParam] == string(ClassRead) || p[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: names its tool %v, want %v, with floor %v and class %v", name, sent, c.sent, p[ClassFloorParam], p[ClassParam])
		}
	}
	theirs := books
	theirs.marks = map[string]string{"over": MarkRecords}
	if p, err := theirs.params(map[string]any{"over": "Ana"}); err != nil || p[SaidOfParam] != nil || p[ClassParam] != string(ClassIrreversible) || p[OwnerAskParam] != OwnerAskEachCall {
		t.Errorf("a look that carries a value of its person's: %v, %v: want it asked for, and no word on its tool", p, err)
	}
	class, by := books.ClassBy()
	was := books.SaidOf(class, by)
	other := books
	other.ReadOnly = false
	class, by = other.ClassBy()
	if of := other.SaidOf(class, by); of == was {
		t.Error("a tool whose app took its mark away is still the look that was read")
	}
	// Where the tool with no mark has a digest too, as a change that its person may speak for, the two never meet: a Card that named
	// the look says nothing of it, nor the other way round.
	digest := func(x Tool) string {
		class, by := x.ClassBy()
		return x.SaidOf(class, by)
	}
	peek := look("studiotime", "STUDIOTIME_PEEK_ROOMS", top)
	bare := peek
	bare.ReadOnly = false
	if a, b := digest(peek), digest(bare); a == "" || b == "" || a == b {
		t.Errorf("a look %q, and the same tool once its app took the mark away %q: want two digests that differ", a, b)
	}
	more := look("acmenotes", "ACMENOTES_LIST_USER_NOTEBOOKS", top+`,"over":{"type":"string"},"share":{"type":"boolean"}`)
	class, by = more.ClassBy()
	if of := more.SaidOf(class, by); of == was || of == "" {
		t.Errorf("a tool that takes a field more: %q", of)
	}
}

// Invariant: the mark that opens a look is its app's own tag, as the connection server hands it on
// Category: authority
// Attack: a tool whose app never tagged it, or says that it can change things, is answered as a look, and is then registered as one
// Refused: the floor that's answered is a read for the tagged one alone, and that's what the connection server registers it by
func TestAnAppsOwnTagIsWhatALookIsAnsweredBy(t *testing.T) {
	mux := classifyRoute(t, "build")
	tool := func(tagged, destructive bool, name string) ClassifyTool {
		return ClassifyTool{VendorTool: name, App: "acmenotes", InputSchema: json.RawMessage(`{"type":"object","properties":{"top":{"type":"integer"}}}`), ReadOnlyHint: tagged, DestructiveHint: destructive}
	}
	const list, peek = "ACMENOTES_LIST_USER_NOTEBOOKS", "ACMENOTES_PEEK_ROOMS"
	body, _ := json.Marshal([]ClassifyTool{tool(true, false, list), tool(false, false, list), tool(true, true, list), tool(true, false, peek), tool(false, false, peek)})
	code, out := askClassify(t, mux, body, signClassify("req_looks", body, "classify:"))
	if code != 200 || len(out.Tools) != 5 {
		t.Fatalf("classify: %d %+v", code, out)
	}
	for i, read := range []bool{true, false, false, true, false} {
		if got := out.Tools[i].Floor == string(ClassRead); got != read || read && out.Tools[i].Class != string(ClassIrreversible) {
			t.Errorf("%d: %+v, want it answered as a look %v", i, out.Tools[i], read)
		}
	}
}

// How many of the looks that 158 apps' lists mark (testdata/looks.txt) a Card may name, of those that ask today, and how many go on
// asking: the count is kept as TestWhatHoldsALook's is.
func TestHowManyLooksACardMayName(t *testing.T) {
	f, err := os.Open("testdata/looks.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	runs, named, asks := 0, 0, 0
	for lines := bufio.NewScanner(f); lines.Scan(); {
		app, name, _ := strings.Cut(lines.Text(), " ")
		x := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Mode: ModeRelay, asked: true, InputSchema: json.RawMessage(`{"type":"object"}`)}
		c, by := x.ClassBy()
		switch {
		case c == ClassRead && !x.handsOut():
			runs++
		case x.SaidOf(c, by) != "":
			named++
		default:
			asks++
		}
	}
	const kept = "testdata/looks-by-mark-count.txt"
	now := fmt.Sprintf("%d run\n%d go once a Card names them\n%d ask\n", runs, named, asks)
	if os.Getenv("LOOKS_COUNT") == "write" {
		if err := os.WriteFile(kept, []byte(now), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(kept); err != nil || now != string(want) {
		t.Errorf("how many looks a Card may name has changed (%v). Run with LOOKS_COUNT=write, and say the difference in the pull request.\nnow:\n%s\nkept:\n%s", err, now, want)
	}
}
