package gateway

import (
	"encoding/json"
	"testing"
)

// trelloBoards is Trello's list of a member's boards as planque registers it:
// the vendor's tool under the taf's own name, planque's read-only mark, and
// the input planque closes (additionalProperties false).
func trelloBoards(vendor string) Tool {
	return Tool{Name: "trello_list_boards", App: "trello", VendorTool: vendor, ReadOnly: true, Universal: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"idMember":{"type":"string"},"filter":{"type":"string"},"fields":{"type":"string"},"lists":{"type":"string"}},"required":[],"additionalProperties":false}`)}
}

const trelloMemberBoards = "TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER"

// Listing a member's boards (GET /1/members/{id}/boards) is a read by its
// reviewed row: "members" there is the path the boards hang from, not a
// list of people. Without the row, the access noun raises it to
// irreversible, as it raises Microsoft Teams' list of team members, which
// stays raised. Every condition of a reviewed read holds: without planque's
// read-only mark, with a destructive or money mark, on another app, renamed,
// with an open or unread input, or on the control server, it is classed as
// without the row.
func TestTrelloMemberBoardsListIsAReviewedRead(t *testing.T) {
	SetControlHosts([]string{"https://control.example"})
	t.Cleanup(func() { SetControlHosts(nil) })
	if c, by := trelloBoards(trelloMemberBoards).ClassBy(); c != ClassRead || by != "" {
		t.Fatalf("a member's boards: %s %q, want read", c, by)
	}
	if c, _ := trelloBoards(trelloMemberBoards).CallClass(map[string]any{"idMember": "me", "filter": "open"}); c != ClassRead {
		t.Errorf("a call for the open boards: %s, want read", c)
	}
	// A board's lists were a read already, by planque's mark and its verb.
	if c := trelloBoards("TRELLO_GET_BOARDS_LISTS_BY_ID_BOARD").Class(); c != ClassRead {
		t.Errorf("a board's lists: %s, want read", c)
	}
	for name, c := range map[string]struct {
		tool Tool
		want Class
	}{
		"not read-only": {func() Tool { t := trelloBoards(trelloMemberBoards); t.ReadOnly = false; return t }(), ClassIrreversible},
		"destructive":   {func() Tool { t := trelloBoards(trelloMemberBoards); t.DestructiveHint = true; return t }(), ClassIrreversible},
		"money marked":  {func() Tool { t := trelloBoards(trelloMemberBoards); t.Money = true; return t }(), ClassMoney},
		"another app":   {func() Tool { t := trelloBoards(trelloMemberBoards); t.App = "asana"; return t }(), ClassIrreversible},
		"no app":        {func() Tool { t := trelloBoards(trelloMemberBoards); t.App = ""; return t }(), ClassIrreversible},
		"renamed":       {trelloBoards("TRELLO_GET_MEMBERS_BOARDS_INVITED_BY_ID_MEMBER"), ClassIrreversible},
		"case of name":  {trelloBoards("trello_get_members_boards_by_id_member"), ClassIrreversible},
		"a member read": {trelloBoards("TRELLO_GET_MEMBERS_ME"), ClassIrreversible},
		"an open input": {func() Tool {
			t := trelloBoards(trelloMemberBoards)
			t.InputSchema = json.RawMessage(`{"type":"object","properties":{"idMember":{"type":"string"}}}`)
			return t
		}(), ClassIrreversible},
		"no input": {func() Tool { t := trelloBoards(trelloMemberBoards); t.InputSchema = nil; return t }(), ClassIrreversible},
		"control": {func() Tool {
			t := trelloBoards(trelloMemberBoards)
			t.Control, t.UpstreamURL = true, "https://control.example/mcp"
			return t
		}(), ClassIrreversible},
		"team members stay raised": {Tool{Name: "list_team_members", App: "microsoft-teams", VendorTool: "MICROSOFT_TEAMS_LIST_TEAM_MEMBERS", ReadOnly: true, Universal: true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"team_id":{"type":"string"}},"additionalProperties":false}`)}, ClassIrreversible},
	} {
		if got := c.tool.Class(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// A call that sends an argument its grant doesn't name is classed as
	// without the row.
	if c, _ := trelloBoards(trelloMemberBoards).CallClass(map[string]any{"idMember": "me", "webhook": "https://x.example"}); c == ClassRead {
		t.Error("a call with an unnamed argument is still the reviewed read")
	}
}

// Trello's table holds the reviewed read, with the method and path of
// Trello's own API reference.
func TestTrelloTableHoldsTheMemberBoardsRead(t *testing.T) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	o, ok := reviewedReadEntry("trello", trelloMemberBoards)
	if !ok {
		t.Fatal("no reviewed read for " + trelloMemberBoards)
	}
	if o.Method != "GET" || o.Path != "/1/members/{id}/boards" || o.Class != ClassRead {
		t.Errorf("row says %s %s as %s", o.Method, o.Path, o.Class)
	}
}

// A reviewed read row on a named tool that isn't one stops the tables
// loading: one that isn't a GET classed read, has no path or why, names an
// operation, or sits on a name that doesn't start with a read verb after its
// app or holds a write, delete, money, irreversible or hand-out word. Only a
// people and access noun is ever lowered past.
func TestAReviewedReadRowThatIsntOneIsRefused(t *testing.T) {
	ok := operationRow{Tool: trelloMemberBoards, Method: "GET", Path: "/1/members/{id}/boards", Class: ClassRead, Why: "a GET of boards"}
	if msg := ok.readFault("trello"); msg != "" {
		t.Fatalf("a good row: %s", msg)
	}
	for name, bad := range map[string]func(*operationRow){
		"write class":       func(o *operationRow) { o.Class = ClassWrite },
		"POST":              func(o *operationRow) { o.Method = "POST" },
		"no path":           func(o *operationRow) { o.Path = "" },
		"no why":            func(o *operationRow) { o.Why = " " },
		"an operation":      func(o *operationRow) { o.Operation = "GetBoards" },
		"no tool":           func(o *operationRow) { o.Tool = "" },
		"no read verb":      func(o *operationRow) { o.Tool = "TRELLO_MEMBERS_BOARDS_BY_ID_MEMBER" },
		"another app's":     func(o *operationRow) { o.Tool = "ASANA_GET_MEMBERS_BOARDS" },
		"a write word":      func(o *operationRow) { o.Tool = "TRELLO_GET_AND_UPDATE_MEMBERS_BOARDS" },
		"a delete verb":     func(o *operationRow) { o.Tool = "TRELLO_DELETE_MEMBERS_BOARDS" },
		"a money word":      func(o *operationRow) { o.Tool = "TRELLO_GET_MEMBERS_PAYMENTS" },
		"an irreversible":   func(o *operationRow) { o.Tool = "TRELLO_GET_MEMBERS_BOARDS_EXPORT" },
		"a hand-out name":   func(o *operationRow) { o.Tool = "TRELLO_GET_BOARD_SHARE_LINK" },
		"held upper":        func(o *operationRow) { o.HeldArgs = []string{"Actions"} },
		"held empty":        func(o *operationRow) { o.HeldArgs = []string{""} },
		"a send in the end": func(o *operationRow) { o.Tool = "TRELLO_GET_MEMBERS_BOARDS_SEND" },
	} {
		o := ok
		bad(&o)
		if o.readFault("trello") == "" {
			t.Errorf("%s: no fault", name)
		}
	}
}
