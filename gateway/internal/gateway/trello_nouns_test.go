package gateway

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

// trelloTool is a tool as planque's relay sends it on a Trello connection:
// its vendor name, its app and planque's read-only mark.
func trelloTool(name string, readOnly bool) Tool {
	return Tool{Name: strings.ToLower(name), VendorTool: name, App: "trello", ReadOnly: readOnly, Universal: true}
}

// Trello's reviewed table names two of the universal nouns that mean
// something else in Trello: "card" is a card on a board, a to-do item, never
// a payment card; "member" is the Trello account a board or card hangs from.
// The four tools the owner's lead-triage taf calls, as planque serves them
// on a Trello grant, take the class their verbs give.
func TestTrellosCardsAndMembersAreWhatTheirVerbsSay(t *testing.T) {
	for _, tc := range []struct {
		name     string
		readOnly bool
		want     Class
	}{
		{"TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER", true, ClassRead},
		{"TRELLO_GET_CARDS_BY_ID_CARD", true, ClassRead},
		{"TRELLO_GET_LISTS_CARDS_BY_ID_LIST", true, ClassRead},
		{"TRELLO_GET_BOARDS_CARDS_BY_ID_BOARD", true, ClassRead},
		{"TRELLO_ADD_CARDS", false, ClassWrite},
		{"TRELLO_GET_BOARDS_LISTS_BY_ID_BOARD", true, ClassRead},
	} {
		if c := trelloTool(tc.name, tc.readOnly).Class(); c != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, c, tc.want)
		}
	}
}

// Everything else a Trello tool's name or marks say still raises it: the row
// drops only its own noun, only on Trello's own tools, only cut by Trello's
// own name, and "member" only on a read planque marks read-only.
func TestTrellosNounRowLowersNothingElse(t *testing.T) {
	for _, tc := range []struct {
		tool Tool
		want Class
	}{
		// Credential and access-grant words keep every noun's raise.
		{trelloTool("TRELLO_GET_MEMBERS_TOKENS_BY_ID_MEMBER", true), ClassIrreversible},
		{trelloTool("TRELLO_GET_TOKENS_MEMBER_BY_TOKEN", true), ClassIrreversible},
		{trelloTool("TRELLO_GET_BOARDS_MEMBERS_INVITED_BY_ID_BOARD", true), ClassIrreversible},
		// "member" is a read's only: a write of members, row or no row,
		// still lets a person in or changes their role.
		{trelloTool("TRELLO_UPDATE_ORGANIZATIONS_MEMBERS_BY_ID_ORG_BY_ID_MEMBER", false), ClassIrreversible},
		{trelloTool("TRELLO_UPDATE_BOARDS_MEMBERS_BY_ID_BOARD", false), ClassIrreversible},
		{trelloTool("TRELLO_ADD_MEMBER_TO_CARD", false), ClassIrreversible},
		// No read without planque's mark, or with the vendor's destructive one.
		{trelloTool("TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER", false), ClassIrreversible},
		{Tool{Name: "b", VendorTool: "TRELLO_GET_CARDS_BY_ID_CARD", App: "trello", ReadOnly: true, DestructiveHint: true, Universal: true}, ClassIrreversible},
		// Verbs and the other words still decide.
		{trelloTool("TRELLO_DELETE_CARDS_BY_ID_CARD", false), ClassDelete},
		{trelloTool("TRELLO_ADD_CARDS_PAYMENT", false), ClassMoney},
		{trelloTool("TRELLO_SEND_CARD", false), ClassIrreversible},
		{trelloTool("TRELLO_CREATE_WEBHOOK", false), ClassIrreversible},
		// Another app's card is a payment card.
		{Tool{Name: "a", VendorTool: "ACME_ADD_CARDS", App: "acme", Universal: true}, ClassMoney},
		{Tool{Name: "a", VendorTool: "ACME_GET_MEMBERS_BOARDS_BY_ID_MEMBER", App: "acme", ReadOnly: true, Universal: true}, ClassIrreversible},
		// A tool not cut by Trello's own name, on a Trello connection.
		{Tool{Name: "a", VendorTool: "STRIPE_ADD_CARDS", App: "trello", Universal: true}, ClassMoney},
		// No app (a sealed or direct connection): the whole name, as before.
		{Tool{Name: "a", VendorTool: "TRELLO_ADD_CARDS", Universal: true}, ClassMoney},
		{Tool{Name: "a", VendorTool: "TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER", ReadOnly: true, Universal: true}, ClassIrreversible},
	} {
		// The rules and the table alone, so an unproved write's own
		// irreversible (a Card can open it) doesn't hide a noun that stopped
		// raising.
		if c := Classify(tc.tool.classedTool()); classRank[c] < classRank[tc.want] {
			t.Errorf("%s on %q (read-only %v): %s by its rules, want at least %s", tc.tool.VendorTool, tc.tool.App, tc.tool.ReadOnly, c, tc.want)
		}
		if c := tc.tool.Class(); classRank[c] < classRank[tc.want] {
			t.Errorf("%s on %q (read-only %v): %s, want at least %s", tc.tool.VendorTool, tc.tool.App, tc.tool.ReadOnly, c, tc.want)
		}
	}
}

// Trello's table holds its two noun rows, each with what the noun means in
// Trello, the vendor's reference and why: card on every Trello tool, member
// on reads only.
func TestTrelloTableNamesCardAndMember(t *testing.T) {
	raw, err := fs.ReadFile(classFiles, "classes/trello.json")
	if err != nil {
		t.Fatal(err)
	}
	var tb struct {
		Nouns []nounRow `json:"nouns"`
	}
	if err := json.Unmarshal(raw, &tb); err != nil {
		t.Fatal(err)
	}
	on := map[string]string{}
	for _, n := range tb.Nouns {
		on[n.Noun] = n.On
		for k, v := range map[string]string{"means": n.Means, "reference": n.Reference, "why": n.Why} {
			if strings.TrimSpace(v) == "" {
				t.Errorf("noun %q: no %s", n.Noun, k)
			}
		}
		if !strings.HasPrefix(n.Reference, "https://developer.atlassian.com/cloud/trello/") {
			t.Errorf("noun %q: reference %q isn't Trello's own", n.Noun, n.Reference)
		}
	}
	if len(on) != 2 || on["card"] != "all" || on["member"] != "reads" {
		t.Errorf("trello's nouns: %v, want card on all and member on reads", on)
	}
}

// A noun row that isn't one is refused, and the tables don't load, so the
// gateway doesn't start.
func TestANounRowThatIsntOneIsRefused(t *testing.T) {
	row := func(noun, on string) string {
		return `{"noun": "` + noun + `", "on": "` + on + `", "means": "a thing", "reference": "https://example.com/ref", "why": "it isn't what the noun says", "tools": ["ACME_GET_` + strings.ToUpper(noun) + `S"]}`
	}
	listing := func(tools string) string {
		return `{"noun": "card", "on": "all", "means": "a thing", "reference": "https://example.com/ref", "why": "w", "tools": ` + tools + `}`
	}
	nouns := func(app string, rows ...string) string {
		return `{"app": "` + app + `", "tools": [], "nouns": [` + strings.Join(rows, ",") + `]}`
	}
	if err := withTables(t, map[string]string{"acme.json": nouns("acme", row("card", "all"), row("member", "reads"))}); err != nil {
		t.Fatalf("a good row: %v", err)
	}
	for name, body := range map[string]string{
		"not a universal noun":             nouns("acme", row("board", "all")),
		"a word that's no noun":            nouns("acme", row("pay_", "all")),
		"a credential word":                nouns("acme", row("api_key", "reads")),
		"oauth":                            nouns("acme", row("oauth", "reads")),
		"webhook":                          nouns("acme", row("webhook", "reads")),
		"invite":                           nouns("acme", row("invite", "reads")),
		"permission":                       nouns("acme", row("permission", "reads")),
		"bank_account":                     nouns("acme", row("bank_account", "reads")),
		"membership, an irreversible word": nouns("acme", row("membership", "reads")),
		"in the app's own name":            nouns("chargebee", row("charge", "all")),
		"an access noun on every tool":     nouns("acme", row("member", "all")),
		"no scope":                         nouns("acme", row("card", "")),
		"another scope":                    nouns("acme", row("card", "writes")),
		"twice":                            nouns("acme", row("card", "all"), row("card", "reads")),
		"no why":                           nouns("acme", `{"noun": "card", "on": "all", "means": "a thing", "reference": "https://example.com/ref"}`),
		"no means":                         nouns("acme", `{"noun": "card", "on": "all", "reference": "https://example.com/ref", "why": "w"}`),
		"no reference":                     nouns("acme", `{"noun": "card", "on": "all", "means": "a thing", "why": "w"}`),
		"a reference that's no link":       nouns("acme", `{"noun": "card", "on": "all", "means": "a thing", "reference": "the docs", "why": "w"}`),
		// A noun row covers only the tools it lists: one listing none, a tool
		// whose name doesn't hold the noun, or the same tool twice.
		"no tools":                nouns("acme", listing(`[]`)),
		"tools left out":          nouns("acme", `{"noun": "card", "on": "all", "means": "a thing", "reference": "https://example.com/ref", "why": "w"}`),
		"a tool without the noun": nouns("acme", listing(`["ACME_GET_BOARDS"]`)),
		"a tool twice":            nouns("acme", listing(`["ACME_GET_CARDS", "ACME_GET_CARDS"]`)),
	} {
		if err := withTables(t, map[string]string{"acme.json": body}); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// "member" is the path segment a member's own boards, cards and Workspaces
// hang from, so those reads are reads. A read that answers people (a
// board's, a Workspace's or a card's members, member search, a profile, the
// signed-in person's own included) keeps its raise through its own reviewed
// held row: a list of people is an access read on every app. Every served
// Trello read of people is pinned here.
func TestTrellosReadsOfPeopleStayRaised(t *testing.T) {
	for _, name := range []string{
		"TRELLO_GET_BOARDS_MEMBERS_BY_ID_BOARD",
		"TRELLO_GET_ORGANIZATIONS_MEMBERS_BY_ID_ORG",
		"TRELLO_GET_CARDS_MEMBERS_BY_ID_CARD",
		"TRELLO_GET_CARDS_MEMBERS_VOTED_BY_ID_CARD",
		"TRELLO_GET_SEARCH_MEMBERS",
		"TRELLO_GET_MEMBERS_BY_ID_MEMBER",
		"TRELLO_GET_MEMBERS_BY_ID_MEMBER_BY_FIELD",
		"TRELLO_GET_MEMBERS_ME",
		"TRELLO_GET_ACTIONS_MEMBER_BY_ID_ACTION",
		"TRELLO_GET_ACTIONS_MEMBER_BY_ID_ACTION_BY_FIELD",
		"TRELLO_GET_ACTIONS_MEMBER_CREATOR_BY_ID_ACTION",
		"TRELLO_GET_ACTIONS_MEMBER_CREATOR_BY_ID_ACTION_BY_FIELD",
		"TRELLO_GET_NOTIFICATIONS_MEMBER_BY_ID_NOTIFICATION",
		"TRELLO_GET_NOTIFICATIONS_MEMBER_BY_ID_NOTIFICATION_BY_FIELD",
		"TRELLO_GET_NOTIFICATIONS_MEMBER_CREATOR_BY_ID_NOTIFICATION",
		"TRELLO_GET_NOTIFICATIONS_MEMBER_CREATOR_BY_ID_NOTIFICATION_B",
		// Raised by their own words, row or no row.
		"TRELLO_GET_BOARDS_MEMBERSHIPS_BY_ID_BOARD",
		"TRELLO_GET_ORGANIZATIONS_MEMBERSHIPS_BY_ID_ORG",
		"TRELLO_GET_ORGANIZATIONS_MEMBERS_INVITED_BY_ID_ORG",
		// Read at main with no noun or row: a token's details, and the
		// guests a board would bill.
		"TRELLO_GET_TOKENS_BY_TOKEN",
		"TRELLO_GET_TOKENS_BY_TOKEN_BY_FIELD",
		"TRELLO_GET_ORG_NEW_BILLABLE_GUESTS_BY_BOARD",
	} {
		if c := trelloTool(name, true).Class(); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
	for _, name := range []string{
		"TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER",
		"TRELLO_GET_MEMBERS_CARDS_BY_ID_MEMBER",
		"TRELLO_GET_MEMBERS_ORGANIZATIONS_BY_ID_MEMBER",
		"TRELLO_GET_MEMBERS_BOARD_STARS_BY_ID_MEMBER",
		"TRELLO_GET_BOARDS_MEMBERS_CARDS_BY_ID_BOARD_BY_ID_MEMBER",
	} {
		if c := trelloTool(name, true).Class(); c != ClassRead {
			t.Errorf("%s: %s, want read", name, c)
		}
	}
}
