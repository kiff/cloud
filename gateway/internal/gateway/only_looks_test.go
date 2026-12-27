package gateway

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// Invariant: a look somebody read runs, whatever its name says, on planque's grants and where its vendor marks it read-only
// Category: authority
// Attack: a taf asks before each look at a team's issues, for the word "team"; or, opened too wide, a tool runs because a list
// names it: one that acts, moves money or pins another operation, one off planque, whose answer comes whole, or one whose
// answer has come to hold a key
// Refused: the list is one signal, and the vendor's mark the other; each of these is held as it was before
func TestALookSomebodyReadRunsWhateverItsNameSays(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	if err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_LIST_ISSUES_BY_TEAM_ID", "ACME_CHECK_MOVE_BATCH", "ACME_LIST_PAYMENTS", "ACME_GET_FILE"]},
		"tools": [{"name": "ACME_CHECK_MOVE_BATCH", "class": "irreversible", "kind": "irreversible", "why": "Held."},
			{"name": "ACME_GET_FILE", "class": "irreversible", "kind": "hands_out", "hands_out": "link", "link_in": ["download_url"], "why": "Its answer carries a link that opens the file."}],
		"hands_out_when": [{"arguments": ["expand"], "names": ["payload"], "hands_out": "credential", "why": "Its answer then holds the key."}]}`}); err != nil {
		t.Fatal(err)
	}
	on := func(name string) Tool {
		u := testPlanque + "/mcp/t1/grt_1"
		return Tool{Name: name, VendorTool: name, App: "acme", ReadOnly: true, Mode: ModeRelay, UpstreamURL: u, Audience: u}
	}
	for _, name := range []string{"ACME_LIST_ISSUES_BY_TEAM_ID", "ACME_CHECK_MOVE_BATCH", "ACME_LIST_PAYMENTS", "ACME_GET_FILE"} {
		tl := on(name)
		if c, by := tl.ClassBy(); c != ClassRead || by != "" || tl.ClassRecord().Unknown || tl.ClassRecord().Floor != string(ClassRead) {
			t.Errorf("%s: %s by %q, recorded %+v; want a read", name, c, by, tl.ClassRecord())
		}
		if p, err := tl.params(map[string]any{"id": "1"}); err != nil || p[OwnerAskParam] != nil {
			t.Errorf("%s: %v %v, want no ask", name, p, err)
		}
		if c, _ := tl.CallClass(map[string]any{"expand": "payload"}); c == ClassRead {
			t.Errorf("%s: a call that asks for a key is a read", name)
		}
	}
	// The list passes over a link's row alone. The tables refuse a list that names a key (TestAListOfLooksCantContradictARow);
	// were one to load, the key would hold it still.
	if tl := on("ACME_GET_FILE"); !tl.rowHolds(HandsOutCredential) || tl.rowHolds(HandsOutLink) {
		t.Error("a look on the list: a key's row must hold it, and a link's must not")
	}
	// A row that says it hands out a link holds wherever the answer comes whole: off planque's grants, on a tool its vendor
	// doesn't mark read-only, and on one connected to hand its links over.
	for why, f := range map[string]func(*Tool){
		"off planque": func(t *Tool) {
			t.UpstreamURL, t.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
		},
		"not marked read-only":             func(t *Tool) { t.ReadOnly = false },
		"connected to hand its links over": func(t *Tool) { t.ReadOnly, t.HandOver = false, true },
	} {
		tl := on("ACME_GET_FILE")
		f(&tl)
		if p, err := tl.params(map[string]any{"id": "1"}); err != nil || p[OwnerAskParam] == nil {
			t.Errorf("a file's link, %s: %v %v, want an ask", why, p, err)
		}
	}
	change := func(f func(*Tool)) Tool { tl := on("ACME_LIST_ISSUES_BY_TEAM_ID"); f(&tl); return tl }
	for why, tl := range map[string]Tool{
		"not on the list":      on("ACME_LIST_TEAM_THINGS"),
		"not marked read-only": change(func(t *Tool) { t.ReadOnly = false }),
		"marked destructive":   change(func(t *Tool) { t.DestructiveHint = true }),
		"money":                change(func(t *Tool) { t.Money = true }),
		"another app's":        change(func(t *Tool) { t.App = "other" }),
		"off planque": change(func(t *Tool) {
			t.UpstreamURL, t.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
		}),
		"pins an operation": change(func(t *Tool) { t.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"PostThings"}`) }),
		"its answer now holds a key": change(func(t *Tool) {
			t.OutputSchema = json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
		}),
	} {
		if c, _ := tl.ClassBy(); c == ClassRead {
			t.Errorf("%s: a read", why)
		}
	}
	// An answer whose shape names a link has it left out, as any look's.
	if c, _ := change(func(t *Tool) {
		t.OutputSchema = json.RawMessage(`{"type":"object","properties":{"download_url":{"type":"string"},"expires_at":{"type":"string"}}}`)
	}).ClassBy(); c != ClassRead {
		t.Errorf("a link in its shape: %s", c)
	}
}

// Invariant: a list that says a tool only looks never stands beside a row that says it does more
// Category: authority
// Attack: a tool that hands out a key, or that changes something, is put on the list, and its row is passed over
// Refused: the tables don't load, and the gateway doesn't start
func TestAListOfLooksCantContradictARow(t *testing.T) {
	row := func(r string) string {
		return `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_GET_X"]}, "tools": [` + r + `]}`
	}
	for why, table := range map[string]string{
		"hands out a key":       row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "hands_out", "hands_out": "credential"}`),
		"a link, and not where": row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "hands_out", "hands_out": "link"}`),
		"a write":               row(`{"name": "ACME_GET_X", "class": "write", "kind": "write"}`),
		"money":                 row(`{"name": "ACME_GET_X", "class": "money", "kind": "money"}`),
		"a delete":              row(`{"name": "ACME_GET_X", "class": "delete", "kind": "delete"}`),
		"a draft":               row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible", "draft": true}`),
		"a condition":           row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible", "condition": {"argument": "mode", "equals": "x", "then": "write"}}`),
		"twice":                 `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_GET_X", "ACME_GET_X"]}, "tools": []}`,
		"no reading said":       `{"app": "acme", "only_looks": {"read": " ", "tools": ["ACME_GET_X"]}, "tools": []}`,
		"no tool":               `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": []}, "tools": []}`,
	} {
		if err := withTables(t, map[string]string{"acme.json": table}); err == nil || !strings.Contains(err.Error(), "only_looks") {
			t.Errorf("%s: %v, want the tables refused", why, err)
		}
	}
	if err := withTables(t, map[string]string{"acme.json": row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible"}`)}); err != nil {
		t.Errorf("a row that only held it: %v", err)
	}
	for _, where := range []string{`"link_in": ["download_url", "@microsoft.graph.downloadUrl", "attachments.url"]`, `"link_signed": true`, `"link_in": ["cancel_url"], "links_kept": ["_links", "uri"]`} {
		if err := withTables(t, map[string]string{"acme.json": row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "hands_out", "hands_out": "link", ` + where + `}`)}); err != nil {
			t.Errorf("a row that held it for its link, and says %s: %v", where, err)
		}
	}
	// A place that can't be one is refused on any row, listed or not.
	for why, r := range map[string]string{
		"no link":             `"class": "irreversible", "kind": "irreversible", "link_in": ["url"]`,
		"a key":               `"class": "irreversible", "kind": "hands_out", "hands_out": "credential", "link_signed": true`,
		"no name":             `"class": "irreversible", "kind": "hands_out", "hands_out": "link", "link_in": [""]`,
		"a name twice":        `"class": "irreversible", "kind": "hands_out", "hands_out": "link", "link_in": ["url", "url"]`,
		"gone and kept":       `"class": "irreversible", "kind": "hands_out", "hands_out": "link", "link_in": ["url"], "links_kept": ["url"]`,
		"kept, and none gone": `"class": "irreversible", "kind": "hands_out", "hands_out": "link", "links_kept": ["url"]`,
	} {
		if err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "tools": [{"name": "ACME_GET_X", ` + r + `}]}`}); err == nil || !strings.Contains(err.Error(), "says where a link is") {
			t.Errorf("%s: %v, want the tables refused", why, err)
		}
	}
}

// Invariant: what was read and stays shut is on no list
// Category: authority
// Attack: a lookup billed each time, a query the caller writes, an export or a key's own read is added among hundreds of names
// Refused: by its name here, with why
func TestWhatStaysShutIsOnNoListOfLooks(t *testing.T) {
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, names := range looksOnly {
		listed += len(names)
	}
	if listed == 0 {
		t.Fatal("no look is listed")
	}
	for why, names := range map[string][]string{
		"billed each time":                                 {"GOOGLESUPER_GEOCODING_API", "GOOGLESUPER_NEARBY_SEARCH", "GOOGLESUPER_TEXT_SEARCH", "GOOGLESUPER_COMPUTE_ROUTE_MATRIX", "GOOGLESUPER_AUTOCOMPLETE", "CLAY_CONTINUE_SEARCH"},
		"a query the caller writes":                        {"SUPABASE_RUN_READ_ONLY_QUERY", "SUPABASE_INVOKE_READ_ONLY_FUNCTION", "SALESFORCE_RUN_SOQL_QUERY", "SALESFORCE_TOOLING_QUERY"},
		"it starts an export":                              {"ZENDESK_CREATE_SUSPENDED_TICKETS_EXPORT", "FRESHDESK_EXPORT_CONTACTS", "INTERCOM_CREATE_DATA_EXPORT", "ZOHO_EXPORT_AUDIT_LOGS", "MAILCHIMP_ADD_EXPORT"},
		"its answer is the way in":                         {"SUPABASE_GET_PROJECT_API_KEYS", "STRIPE_LIST_FILE_LINKS", "DROPBOX_GET_COPY_REFERENCE", "AGENT_MAIL_GET_API_KEY", "PIPEDRIVE_REQUEST_AUTHORIZATION", "SALESFORCE_SOBJECT_USER_PASSWORD"},
		"its text can carry a way in":                      {"HUBSPOT_BATCH_READ_WORKFLOWS"},
		"a way in that isn't a link, or an id that is one": {"GITHUB_GET_GIST", "STRIPE_LIST_CHECKOUT_SESSIONS", "ZOOM_GET_A_MEETING", "ZOOM_LIST_ALL_RECORDINGS", "CAL_FETCH_ALL_BOOKINGS", "DISCORDBOT_LIST_GUILD_INVITES", "DROPBOX_GET_FILE_REQUEST"},
		"to be read again":                                 {"HUBSPOT_GET_CRM_EXPORT_STATUS", "INTERCOM_DOWNLOAD_DATA_EXPORT", "INTERCOM_EXPORT_WORKFLOW", "ZOHO_GET_AUDIT_LOG_EXPORT", "GITHUB_GET_DETAILS_ABOUT_A_CODESPACE_EXPORT", "DISCORDBOT_INVITE_RESOLVE", "EXCEL_RESOLVE_SHARED_WORKBOOK", "DROPBOX_GET_SHARED_LINK_METADATA", "DROPBOX_EXPORT_FILE"},
	} {
		for app, list := range looksOnly {
			for _, n := range names {
				if slices.Contains(list, n) {
					t.Errorf("%s lists %s: %s", app, n, why)
				}
			}
		}
	}
}

// Invariant: each tool on a list of looks is one whose reading says that it only looks
// Category: authority
// Attack: a read that was held, for its key, its price or what it starts, is added to a list, with the record's hash beside it
// Refused: testdata/looks-read.tsv holds what was found for each tool read, and a list names only those found to look. The
// count, by what was found, is pinned: a list that grows says by how many, and of which kind
func TestEveryListedLookWasReadAsOne(t *testing.T) {
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/looks-read.tsv")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		tool, verdict, ok := strings.Cut(line, "\t")
		if _, twice := found[tool]; !ok || twice {
			t.Fatalf("looks-read.tsv: %q isn't one tool and its verdict, once", line)
		}
		found[tool] = verdict
	}
	want := map[string]int{"only looks": 487, "only looks, as its row says": 197, "only looks, at who may get in": 90, "only looks, its link left out": 245, "only looks, at its vendor's page": 87}
	got := map[string]int{}
	for app, names := range looksOnly {
		for _, n := range names {
			got[found[n]]++
			if _, ok := want[found[n]]; !ok {
				t.Errorf("%s lists %s, whose reading says %q", app, n, found[n])
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("listed by what was found: %v, want %v", got, want)
	}
	// What stays shut is held by a row that says what it hands out, never by a word in its name: a name is no reason, and
	// somebody who clears it would open the tool.
	shut := 0
	for tool, verdict := range found {
		if !strings.HasPrefix(verdict, "stays shut") {
			continue
		}
		shut++
		held := false
		for _, rows := range tables {
			held = held || rows[tool].handsOut != ""
		}
		if !held {
			t.Errorf("%s stays shut, and no row says what it hands out", tool)
		}
	}
	if shut != 24 {
		t.Errorf("%d stay shut, want 24", shut)
	}
}

// Invariant: a tool somebody read and found to only look is on its app's list, or is one its vendor doesn't mark read-only
// Category: correctness
// Attack: a whole app is missing from the copy of the vendors' marks, so what was read of it is never listed and asks for good
// Refused: every such reading is listed, and is in that copy; the ones left are named, with why
func TestEveryLookThatWasReadIsListed(t *testing.T) {
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	lines := func(name string) []string {
		raw, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
	marked, listed := map[string]bool{}, map[string]bool{}
	for _, l := range lines("looks.txt") {
		_, tool, _ := strings.Cut(l, " ")
		marked[tool] = true
	}
	for _, names := range looksOnly {
		for _, n := range names {
			listed[n] = true
		}
	}
	unmarked := map[string]string{
		"JIRA_ANALYSE_EXPRESSION":           "a POST its vendor marks as creating",
		"JIRA_PARSE_JQL_QUERIES":            "a POST its vendor marks as creating",
		"GITHUB_RENDER_A_MARKDOWN_DOCUMENT": "a POST its vendor marks as creating",
		"ASHBY_INFO_TAKE_HOME_ASSIGNMENT":   "not in its vendor's published list",
	}
	for _, l := range lines("looks-read.tsv") {
		tool, verdict, _ := strings.Cut(l, "\t")
		if !strings.HasPrefix(verdict, "only looks") {
			continue
		}
		_, left := unmarked[tool]
		if listed[tool] == left || !left && !marked[tool] {
			t.Errorf("%s, %q: listed %v, marked by its vendor in our copy %v, left out here %v", tool, verdict, listed[tool], marked[tool], left)
		}
	}
}

// Invariant: a word in its name holds no tool somebody read, and its description and arguments still do
// Category: correctness
// Attack: a look says "raw" in its name, so its vendor's read-only mark is dropped and it asks each time; or, opened by name, a
// tool nobody read, or one that runs whatever it's given, runs unasked
// Refused: only a listed look, marked by its vendor, whose words and arguments say nothing of a change
func TestAWordInItsNameHoldsNoLookThatWasRead(t *testing.T) {
	raw := ClassifyTool{VendorTool: "GITHUB_GET_RAW_REPOSITORY_CONTENT", App: "github", ReadOnlyHint: true, Description: "Gets a file as it is."}
	if r := raw.tool().ClassRecord(); r.Class != string(ClassRead) || r.Floor != string(ClassRead) {
		t.Errorf("a file's own content, marked read-only and read: %+v, want a read", r)
	}
	for why, change := range map[string]func(*ClassifyTool){
		"nobody read it":        func(a *ClassifyTool) { a.VendorTool = "GITHUB_GET_RAW_THING" },
		"its vendor marks none": func(a *ClassifyTool) { a.ReadOnlyHint = false },
		"it runs a document": func(a *ClassifyTool) {
			a.InputSchema = json.RawMessage(`{"type":"object","properties":{"graphql":{"type":"string"}}}`)
		},
		"its words say it writes": func(a *ClassifyTool) { a.Description = "May perform mutations." },
		"its answer's format has a key": func(a *ClassifyTool) {
			a.OutputSchema = json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
		},
	} {
		a := raw
		change(&a)
		if r := a.tool().ClassRecord(); r.Class == string(ClassRead) {
			t.Errorf("%s: %+v, want it held", why, r)
		}
	}
}

// Invariant: what our own row calls a read runs on planque's connections, whatever word its name holds, and nowhere else
// Category: authority
// Attack: "what did we get paid this week" asks, for the word payment; or, once it runs, a look beside it runs too whose
// answer can carry a link for whoever holds it
// Refused: these run there and still ask on any other connection; the ones with an expand, a card or a page to pay at still ask
func TestWhatOurRowCallsAReadRunsWhateverItsName(t *testing.T) {
	look := func(app, name string, planque bool) Class {
		c, _ := ClassifyBy(ClassedTool{App: app, Name: name, ReadOnly: true, Planque: planque})
		return c
	}
	for _, l := range [][2]string{
		{"quickbooks", "QUICKBOOKS_QUERY_PAYMENTS"}, {"quickbooks", "QUICKBOOKS_GET_PAYMENT"},
		{"quickbooks", "QUICKBOOKS_CUSTOMER_BALANCE_REPORT"}, {"quickbooks", "QUICKBOOKS_GET_REPORT_AGED_PAYABLES"},
		{"stripe", "STRIPE_LIST_PAYOUTS"}, {"stripe", "STRIPE_LIST_REFUNDS"}, {"stripe", "STRIPE_LIST_TRANSFERS"},
		{"stripe", "STRIPE_POST_V1_CUSTOMERS_SEARCH_CUSTOMERS"},
		{"outlook", "OUTLOOK_LIST_REMINDERS"}, {"outlook", "OUTLOOK_WHO_AM_I"}, {"gmail", "GMAIL_WHO_AM_I"},
	} {
		if c := look(l[0], l[1], true); c != ClassRead {
			t.Errorf("%s on planque's connections: %s, want a read", l[1], c)
		}
		if c := look(l[0], l[1], false); !c.Gated() {
			t.Errorf("%s on another connection: %s, want what its name says", l[1], c)
		}
	}
	for _, l := range [][2]string{
		{"stripe", "STRIPE_LIST_CHARGE_REFUNDS"}, {"stripe", "STRIPE_GET_TRANSFER_REVERSAL"}, // each takes an expand
		{"stripe", "STRIPE_LIST_PAYMENT_INTENTS"}, {"stripe", "STRIPE_LIST_PAYMENT_LINKS"},
		{"quickbooks", "QUICKBOOKS_LIST_CARDS"}, {"quickbooks", "QUICKBOOKS_GET_PAYMENT_PDF"},
	} {
		if c := look(l[0], l[1], true); !c.Gated() {
			t.Errorf("%s: %s, want it to ask still", l[1], c)
		}
	}
}

// Invariant: a person's own address book is looked at with no question, and who may get in, a directory and hidden data ask
// Category: authority
// Attack: "what's the plumber's number" asks; or, once it runs, the same look is sent an expand for what another app stored on
// the contact, or the organization's whole directory opens with it
// Refused: contacts and the people somebody deals with run on planque's connections; the others ask, and so does that expand
func TestAnAddressBookIsLookedAtWithNoQuestion(t *testing.T) {
	look := func(app, name string) Tool {
		return Tool{Name: strings.ToLower(name), VendorTool: name, App: app, ReadOnly: true, Mode: ModeRelay, asked: true}
	}
	for _, l := range [][2]string{
		{"outlook", "OUTLOOK_LIST_USER_CONTACTS"}, {"outlook", "OUTLOOK_SEARCH_PEOPLE"}, {"outlook", "OUTLOOK_GET_CONTACT_FOLDERS"}, {"outlook", "OUTLOOK_GET_SCHEDULE"},
		{"gmail", "GMAIL_GET_CONTACTS"}, {"gmail", "GMAIL_SEARCH_PEOPLE"}, {"googlesuper", "GOOGLESUPER_GET_PEOPLE"},
	} {
		if c := look(l[0], l[1]).Class(); c != ClassRead {
			t.Errorf("%s on planque's connections: %s, want a read", l[1], c)
		}
		if c, _ := ClassifyBy(ClassedTool{App: l[0], Name: l[1], ReadOnly: true}); c != ClassIrreversible {
			t.Errorf("%s on another connection: %s, want irreversible", l[1], c)
		}
	}
	for _, l := range [][2]string{
		{"outlook", "OUTLOOK_LIST_USERS"}, {"outlook", "OUTLOOK_GET_USER_BY_EMAIL"}, {"outlook", "OUTLOOK_GET_CONTACT_EXTENSION"},
		{"outlook", "OUTLOOK_LIST_CALENDAR_PERMISSIONS"},
	} {
		if c := look(l[0], l[1]).Class(); !c.Gated() {
			t.Errorf("%s: %s, want it to ask still", l[1], c)
		}
	}
	contacts := look("outlook", "OUTLOOK_LIST_USER_CONTACTS")
	for _, asks := range []any{[]any{"singleValueExtendedProperties"}, "Extensions($filter=id eq 'x')", []any{"multiValueExtendedProperties"}} {
		if !contacts.handsOutOnCall(map[string]any{"user_id": "me", "expand": asks}) {
			t.Errorf("contacts with %v: runs, and it answers what another app stored on them", asks)
		}
	}
	if contacts.handsOutOnCall(map[string]any{"user_id": "me", "select": []any{"displayName", "businessPhones"}}) {
		t.Error("contacts with a name and a phone number asked for: asks")
	}
}

// Invariant: a shop's own orders, payouts, invoices and tickets are looked at with no question, their way in left out
// Category: authority
// Attack: "what did this customer order" asks each time; or, once it runs, a look beside it runs too whose answer is a link
// Refused: these run on planque's connections, each by a row that says where its way in is, or that has none; what a buyer
// pays or recovers a cart with, an export's link, a gift card and the raw refunds ask still
func TestAShopsOwnLooksRunAndTheirWaysInAreNamed(t *testing.T) {
	for _, l := range []struct {
		app, name string
		out       []string
	}{
		{"shopify", "SHOPIFY_GET_ORDER", []string{"order_status_url", "token", "receipt", "landing_site", "referring_site"}},
		{"shopify", "SHOPIFY_GET_CUSTOMER_ORDERS", []string{"order_status_url", "token", "receipt"}},
		{"shopify", "SHOPIFY_LIST_DRAFT_ORDERS", []string{"invoice_url", "landing_site", "referring_site"}},
		{"shopify", "SHOPIFY_LIST_PAYMENTS_PAYOUTS", nil},
		{"moneybird", "MONEYBIRD_LIST_SALES_INVOICES", []string{"url", "public_view_code", "payment_url"}},
		{"bexio", "BEXIO_SEARCH_INVOICES", []string{"network_link"}},
		{"freshdesk", "FRESHDESK_VIEW_TICKET", []string{"attachment_url", "thumb_url"}},
	} {
		if c, _ := ClassifyBy(ClassedTool{App: l.app, Name: l.name, ReadOnly: true, Planque: true}); c != ClassRead {
			t.Errorf("%s: %s, want a read", l.name, c)
		}
		row, _ := tableEntry(l.app, l.name)
		for _, field := range l.out {
			if !slices.Contains(row.linkIn, field) {
				t.Errorf("%s: its row doesn't name %s, so planque can't leave it out", l.name, field)
			}
		}
	}
	for _, name := range []string{"SHOPIFY_GET_ABANDONMENT", "SHOPIFY_GET_BULK_OPERATION", "SHOPIFY_GET_GIFT_CARD_BY_ID", "SHOPIFY_GET_ORDER_REFUNDS", "SHOPIFY_LIST_USERS"} {
		if c, _ := ClassifyBy(ClassedTool{App: "shopify", Name: name, ReadOnly: true, Planque: true}); !c.Gated() {
			t.Errorf("%s: %s, want it to ask still", name, c)
		}
	}
}

// Invariant: no app KIFF has a table for is missing from the copy of the vendors' marks
// Category: correctness
// Attack: an app's looks aren't in testdata/looks.txt, so nobody counts that they ask, and none is ever opened: it was so for
// eight apps, then for Shopify, and for Agent Mail
// Refused: each table's app is in the copy, or is named here with why it has none
func TestNoAppIsMissingFromTheVendorsMarks(t *testing.T) {
	none := map[string]string{
		"browser":                "the hosted browser, which no vendor lists",
		"phone":                  "the phone line, which no vendor lists",
		"qonto":                  "no bank is connected",
		"kiff-eval-desk":         "a desk of our own, for checks",
		"kiff-eval-connect-desk": "a desk of our own, for checks",
	}
	raw, err := os.ReadFile("testdata/looks.txt")
	if err != nil {
		t.Fatal(err)
	}
	in := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		app, _, _ := strings.Cut(l, " ")
		in[app] = true
	}
	files, err := os.ReadDir("classes")
	if err != nil || len(files) == 0 {
		t.Fatal(err, "no tables")
	}
	for _, f := range files {
		app := strings.TrimSuffix(f.Name(), ".json")
		_, said := none[app]
		if in[app] == said {
			t.Errorf("%s: in the copy of the vendors' marks %v, named as having none %v. Take its reads from the relay's generated list of the app's tools", app, in[app], said)
		}
	}
}
