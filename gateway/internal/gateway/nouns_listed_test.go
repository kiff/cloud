package gateway

import (
	"slices"
	"strings"
	"testing"
)

// An app's noun row lowers only the tools it lists: those are the tools a
// review read. A read the vendor adds later that names the noun
// (a people read under "user" or "member") keeps every raise it had, so no
// new tool is ever lowered without review (sr-vendor-live-list).
func TestANounRowLowersOnlyTheToolsItsTableLists(t *testing.T) {
	for _, c := range []struct{ app, name string }{
		{"outlook", "OUTLOOK_LIST_USER_DIRECT_REPORTS"},
		{"outlook", "OUTLOOK_GET_USER_MANAGER"},
		{"outlook", "OUTLOOK_GET_USER_PHOTO"},
		{"outlook", "OUTLOOK_LIST_USER_PEOPLE"},
		{"github", "GITHUB_LIST_USER_FOLLOWERS_NEW"},
		{"github", "GITHUB_GET_USER_EMAILS_NEW"},
		{"trello", "TRELLO_GET_MEMBERS_FRIENDS_NEW"},
		{"trello", "TRELLO_GET_MEMBERS_EMAIL_NEW"},
		// A money noun on "all": an unlisted tool keeps its raise too.
		{"trello", "TRELLO_GET_CARDS_NEW"},
		{"github", "GITHUB_GET_PROJECT_CARD_NEW"},
	} {
		if nounListed(c.app, c.name) {
			t.Fatalf("%s is in a noun row of %s's: the case needs a tool none lists", c.name, c.app)
		}
		tool := Tool{Name: strings.ToLower(c.name), VendorTool: c.name, App: c.app, ReadOnly: true, Universal: true}
		if got := tool.Class(); got == ClassRead {
			t.Errorf("%s (in no noun row of %s's): read, want its noun's raise", c.name, c.app)
		}
	}
	// The tools the rows list, as reviewed, are still reads.
	for _, c := range []struct{ app, name string }{
		{"outlook", "OUTLOOK_LIST_USER_CALENDAR_VIEW"},
		{"trello", "TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER"},
	} {
		if !nounListed(c.app, c.name) {
			t.Fatalf("%s isn't in a noun row of %s's", c.name, c.app)
		}
		tool := Tool{Name: strings.ToLower(c.name), VendorTool: c.name, App: c.app, ReadOnly: true, Universal: true}
		if got := tool.Class(); got != ClassRead {
			t.Errorf("%s (listed): %s, want read", c.name, got)
		}
	}
}

// nounListed says whether one of app's noun rows lists the tool name.
func nounListed(app, name string) bool {
	tablesOnce.Do(loadTables)
	for _, n := range appNouns[app] {
		if slices.Contains(n.Tools, name) {
			return true
		}
	}
	return false
}
