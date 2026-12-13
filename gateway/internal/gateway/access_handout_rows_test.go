package gateway

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// handOutWords is how a reviewed row's why says its call gives its caller
// something that lets whoever holds it in: a credential, or a bearer link.
var handOutWords = regexp.MustCompile(`(?i)(whoever holds|anyone holding|anyone with the link|public link anyone|lets its holder|for another holder|session, key or link|signing secret|access token|api key|jwt secret|secret's value|tokens themselves|no sign-in)`)

// notHandedOut are rows whose why reads like a handout but whose call gives
// its caller none, each with the reason. Each still asks as its class says.
var notHandedOut = map[string]string{
	// Its name ends in a token, but it takes one away.
	"SHOPIFY_DELETE_STOREFRONT_ACCESS_TOKEN": "deletes a token, hands none out",
	// Reads of a file whose public sharing is already on: the link exists, and the read makes none.
	"SLACK_LIST_FILES_WITH_FILTERS_IN_SLACK":              "a link already public",
	"SLACK_RETRIEVE_DETAILED_INFORMATION_ABOUT_A_FILE":    "a link already public",
	"SLACK_SEARCH_FILES":                                  "a link already public",
	"SLACKBOT_LIST_FILES_WITH_FILTERS_IN_SLACK":           "a link already public",
	"SLACKBOT_RETRIEVE_DETAILED_INFORMATION_ABOUT_A_FILE": "a link already public",
	"SLACKBOT_SEARCH_FILES":                               "a link already public",
}

type handOutRow struct {
	app, name, why, handsOut string
	class                    Class
}

func handOutRows(t *testing.T) []handOutRow {
	t.Helper()
	entries, err := classFiles.ReadDir("classes")
	if err != nil {
		t.Fatal(err)
	}
	var rows []handOutRow
	for _, e := range entries {
		raw, err := classFiles.ReadFile("classes/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			App   string `json:"app"`
			Tools []struct {
				Name     string `json:"name"`
				Class    Class  `json:"class"`
				Why      string `json:"why"`
				HandsOut string `json:"hands_out"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		for _, r := range f.Tools {
			rows = append(rows, handOutRow{strings.ToLower(f.App), r.Name, r.Why, r.HandsOut, r.Class})
		}
	}
	return rows
}

// Every reviewed row that hands out a credential or a bearer link is marked
// so (hands_out), and every marked row asks its owner on every call, whatever
// a Card counts and whatever planque's read-only mark says. A row whose why
// says it hands one out, or whose name ends in one (handsOutAccess), carries
// the mark unless notHandedOut says why not. Planted: a mark taken off a row,
// or Tool.ownerAsk not reading it, fails here.
func TestEveryReviewedRowThatHandsOutAccessAsksOnEveryCall(t *testing.T) {
	marked, seen := 0, map[string]bool{}
	for _, r := range handOutRows(t) {
		seen[r.name] = true
		says := handOutWords.MatchString(r.why) || handsOutAccess(strings.ToLower(r.name))
		_, excepted := notHandedOut[r.name]
		switch {
		case r.handsOut == "" && says && !excepted:
			t.Errorf("%s %s: its why says it hands out access, and it carries no hands_out: %q", r.app, r.name, r.why)
		case r.handsOut != "" && excepted:
			t.Errorf("%s %s: marked hands_out and listed in notHandedOut", r.app, r.name)
		case r.handsOut != "" && !says:
			t.Errorf("%s %s: marked hands_out %q, but its why doesn't say what it hands out: %q", r.app, r.name, r.handsOut, r.why)
		}
		if r.handsOut == "" {
			continue
		}
		marked++
		for _, readOnly := range []bool{false, true} {
			tool := realTool{r.app, r.name, r.why}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s %s (read-only %v): a Card's count answers it: %v", r.app, r.name, readOnly, p)
			}
		}
	}
	for name := range notHandedOut {
		if !seen[name] {
			t.Errorf("notHandedOut lists %s, which no table has", name)
		}
	}
	for _, rt := range handsOutOnReview {
		if !seen[rt.name] {
			t.Errorf("the plant's %s isn't in a table", rt.name)
		}
	}
	if marked < len(handsOutOnReview) {
		t.Errorf("%d rows marked, fewer than the plant's %d", marked, len(handsOutOnReview))
	}
}

// A row that only lets a person in (a calendar share, a channel invite) or
// stores a secret hands nothing to the caller: it stays answered by a Card
// that opens and counts it, as row 7 B lets the owner choose.
func TestARowThatLetsAPersonInIsCountedAsTheOwnerOpensIt(t *testing.T) {
	for _, rt := range []realTool{
		{"outlook", "OUTLOOK_CREATE_CALENDAR_PERMISSION", "shares a calendar with a person"},
		{"slack", "SLACK_INVITE_USER_TO_CHANNEL", "gives the people it names the channel"},
		{"stripe", "STRIPE_CREATE_APPS_SECRET", "stores a secret, hands none out"},
		{"quickbooks", "QUICKBOOKS_SEND_CREDIT_MEMO", "emails a person, hands the caller nothing"},
	} {
		p, err := rt.managed().params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != nil || asksEveryCall(p) {
			t.Errorf("%s %s (%s): asks on every call: %v", rt.app, rt.name, rt.does, p)
		}
	}
}

// QuickBooks' free queries and its change feed answer Attachable's
// TempDownloadUri as QUICKBOOKS_QUERY_ATTACHABLE does: nothing holds a query
// to its own entity. Each asks on every call, so a Card that opens
// QUICKBOOKS_QUERY_INVOICES and counts it never lets a taf fetch every
// attachment's link without asking.
func TestQuickBooksFreeQueriesAskOnEveryCall(t *testing.T) {
	for _, name := range []string{
		"QUICKBOOKS_GET_CHANGED_ENTITIES", "QUICKBOOKS_LIST_DEPARTMENTS", "QUICKBOOKS_QUERY_ACCOUNT",
		"QUICKBOOKS_QUERY_ACCOUNTS", "QUICKBOOKS_QUERY_BILLS", "QUICKBOOKS_QUERY_CUSTOMERS",
		"QUICKBOOKS_QUERY_ENTITIES", "QUICKBOOKS_QUERY_ESTIMATES", "QUICKBOOKS_QUERY_INVOICES",
		"QUICKBOOKS_QUERY_ITEMS", "QUICKBOOKS_QUERY_VENDORS",
	} {
		p, err := realTool{"quickbooks", name, "a free query"}.managed().params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s: a Card's count answers it: %v", name, p)
		}
	}
}

// The loader takes a hands_out only as a credential or a link, and only on a
// row classed irreversible or worse: a mark on a write or a read, or a value
// it doesn't know, fails the tables' load.
func TestAHandOutMarkBelowIrreversibleFailsTheLoad(t *testing.T) {
	for _, c := range []struct {
		handsOut string
		class    Class
		holds    bool
	}{
		{"", ClassRead, true},
		{HandsOutLink, ClassIrreversible, true},
		{HandsOutCredential, ClassMoney, true},
		{HandsOutLink, ClassWrite, false},
		{HandsOutCredential, ClassRead, false},
		{"url", ClassIrreversible, false},
	} {
		if got := handsOutHolds(c.handsOut, c.class); got != c.holds {
			t.Errorf("hands_out %q on %s: holds %v, want %v", c.handsOut, c.class, got, c.holds)
		}
	}
}
