package gateway

import (
	"encoding/json"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// withTables loads the class tables from files (name → JSON, under classes/)
// in place of the embedded ones, and puts the embedded ones back after the
// test. It returns the tables' load error.
func withTables(t *testing.T, files map[string]string) error {
	t.Helper()
	m := fstest.MapFS{}
	for name, body := range files {
		m["classes/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	reset := func(f fs.FS) {
		classFS, tablesOnce, tablesErr = f, sync.Once{}, nil
		tables, drafts, handsOutRules, handsOutUnlessRules = nil, nil, nil, nil
	}
	t.Cleanup(func() { reset(classFiles) })
	reset(m)
	return ClassTablesErr()
}

func table(app string, rows ...string) string {
	return `{"app": "` + app + `", "tools": [` + strings.Join(rows, ",") + `]}`
}

// Every row of every embedded table says what its call does (kind), and the
// kind agrees with its class and hands_out: the tables load, so the gateway
// starts.
func TestEveryClassTableRowSaysItsKind(t *testing.T) {
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.ReadDir(classFiles, "classes")
	rows := 0
	for _, e := range entries {
		raw, _ := fs.ReadFile(classFiles, "classes/"+e.Name())
		var tb ClassTable
		if err := json.Unmarshal(raw, &tb); err != nil {
			t.Fatal(e.Name(), err)
		}
		for _, tool := range tb.Tools {
			rows++
			if !kindHolds(tool.Kind, tool.Class, tool.HandsOut) {
				t.Errorf("%s %s: kind %q as %s with hands_out %q", e.Name(), tool.Name, tool.Kind, tool.Class, tool.HandsOut)
			}
		}
	}
	if rows < 1800 {
		t.Fatalf("read %d rows: the tables weren't all read", rows)
	}
}

// A table whose row says a kind its class doesn't give isn't read, and the
// gateway doesn't start (cmd/gateway refuses on ClassTablesErr).
func TestATableWhoseKindDisagreesIsNotRead(t *testing.T) {
	for _, c := range []struct{ why, row string }{
		{"no kind", `{"name": "ACME_GET_NOTE", "class": "read"}`},
		{"a read kind on a write", `{"name": "ACME_UPDATE_NOTE", "class": "write", "kind": "read"}`},
		{"a write kind on a read", `{"name": "ACME_GET_NOTE", "class": "read", "kind": "write"}`},
		{"hands_out with nothing handed out", `{"name": "ACME_GET_LINK", "class": "irreversible", "kind": "hands_out"}`},
		{"a link handed out under another kind", `{"name": "ACME_GET_LINK", "class": "irreversible", "kind": "irreversible", "hands_out": "link"}`},
		{"a kind no one knows", `{"name": "ACME_SEND_NOTE", "class": "irreversible", "kind": "finalise"}`},
		{"a money kind on a read", `{"name": "ACME_GET_NOTE", "class": "read", "kind": "money"}`},
		{"a hands_out kind on a money row", `{"name": "ACME_PAY_LINK", "class": "money", "kind": "hands_out", "hands_out": "link"}`},
		{"a draft with a condition", `{"name": "ACME_SEND_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true, "condition": {"argument": "status", "equals": "draft", "then": "write"}}`},
		{"a draft with fixed arguments", `{"name": "ACME_SEND_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true, "fixed": {"x": 1}}`},
	} {
		if err := withTables(t, map[string]string{"acme.json": table("acme", c.row)}); err == nil {
			t.Errorf("%s: the table was read", c.why)
		}
	}
	twice := table("acme", `{"name": "ACME_GET_NOTE", "class": "read", "kind": "read"}`, `{"name": "ACME_GET_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true}`)
	if err := withTables(t, map[string]string{"acme.json": twice}); err == nil {
		t.Error("a tool with a reviewed row and a draft row: the table was read")
	}
	draftFirst := table("acme", `{"name": "ACME_GET_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true}`, `{"name": "ACME_GET_NOTE", "class": "read", "kind": "read"}`)
	if err := withTables(t, map[string]string{"acme.json": draftFirst}); err == nil {
		t.Error("a tool with a draft row, then a reviewed row: the table was read")
	}
	// Two drafts for one tool: the later can't drop the earlier's raise unseen.
	twoDrafts := table("acme", `{"name": "ACME_GET_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true}`, `{"name": "ACME_GET_NOTE", "class": "read", "kind": "read", "draft": true}`)
	if err := withTables(t, map[string]string{"acme.json": twoDrafts}); err == nil {
		t.Error("a tool with two draft rows: the table was read")
	}
	opensDraft := `{"app": "acme", "tools": [{"name": "ACME_SEND_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true}],
		"categories": {"notes": {"opens": [{"name": "ACME_SEND_NOTE", "condition": {"argument": "to", "equals": "me", "then": "write"}}]}}}`
	if err := withTables(t, map[string]string{"acme.json": opensDraft}); err == nil {
		t.Error("a category that opens a draft row: the table was read")
	}
	if err := withTables(t, map[string]string{"acme.json": table("acme", `{"name": "ACME_GET_NOTE", "class": "read", "kind": "read"}`)}); err != nil {
		t.Errorf("a row whose kind agrees: %v", err)
	}
}

// Test 3 (design/class-by-kind.md): a name never lowers. A reviewed kind read
// on a tool whose name says delete stays delete, and one on a tool a name
// raises (a read of users) stays raised: a row only raises.
func TestAReviewedReadKindNeverLowersWhatTheNameSays(t *testing.T) {
	err := withTables(t, map[string]string{"acme.json": table("acme",
		`{"name": "ACME_DELETE_NOTE", "class": "read", "kind": "read"}`,
		`{"name": "ACME_LIST_WORKSPACE_USERS", "class": "read", "kind": "read"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if c := Classify(ClassedTool{App: "acme", Name: "ACME_DELETE_NOTE", ReadOnly: true}); c != ClassDelete {
		t.Errorf("ACME_DELETE_NOTE with a reviewed kind read: %s, want delete", c)
	}
	if c := Classify(ClassedTool{App: "acme", Name: "ACME_LIST_WORKSPACE_USERS", ReadOnly: true}); c != ClassIrreversible {
		t.Errorf("ACME_LIST_WORKSPACE_USERS with a reviewed kind read: %s, want irreversible", c)
	}
}

// Test 4: a draft row never lowers, and counts for nothing as review. A draft
// kind read on a tool held as unknown leaves it held as unknown; a draft
// irreversible row raises a write but never makes it reviewed, proved, known
// or named; a draft that says a call hands out a link makes it ask.
func TestADraftRowOnlyRaises(t *testing.T) {
	err := withTables(t, map[string]string{"acme.json": table("acme",
		`{"name": "ACME_WHO_AM_I", "class": "read", "kind": "read", "draft": true}`,
		`{"name": "ACME_UPDATE_NOTE", "class": "irreversible", "kind": "irreversible", "draft": true}`,
		`{"name": "ACME_GET_NOTE", "class": "irreversible", "kind": "hands_out", "hands_out": "link", "draft": true}`,
		`{"name": "ACME_PING_SERVER", "class": "irreversible", "kind": "irreversible", "draft": true}`)})
	if err != nil {
		t.Fatal(err)
	}
	tool := func(name string, readOnly bool) Tool {
		return Tool{Name: name, VendorTool: name, App: "acme", ReadOnly: readOnly}
	}
	held := tool("ACME_WHO_AM_I", true)
	if c, by := held.ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("ACME_WHO_AM_I with a draft kind read: %s by %q, want irreversible by unknown", c, by)
	}
	// A draft irreversible row on a tool held as unknown leaves why as it was:
	// a draft isn't review, so it doesn't clear unknown as a reviewed row does.
	if c, by := tool("ACME_PING_SERVER", true).ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("ACME_PING_SERVER with a draft irreversible row: %s by %q, want irreversible by unknown", c, by)
	}
	update := tool("ACME_UPDATE_NOTE", false)
	if c, _ := update.ClassBy(); c != ClassIrreversible {
		t.Errorf("ACME_UPDATE_NOTE with a draft irreversible row: %s, want irreversible", c)
	}
	for _, tt := range []Tool{held, update, tool("ACME_GET_NOTE", true)} {
		c, _ := tt.ClassBy()
		if tt.classReviewed(c) {
			t.Errorf("%s: a draft row made it reviewed", tt.Name)
		}
		if !tt.unproved() {
			t.Errorf("%s: a draft row proved it", tt.Name)
		}
		if tt.known() && !tt.DestructiveHint {
			t.Errorf("%s: a draft row made it known", tt.Name)
		}
		if TableNames("acme", tt.Name) {
			t.Errorf("%s: a draft row named it", tt.Name)
		}
	}
	get := tool("ACME_GET_NOTE", true)
	if c, _ := get.ClassBy(); c != ClassIrreversible || !get.handsOut() {
		t.Errorf("ACME_GET_NOTE with a draft hands_out row: %s, hands out %v; want irreversible, asking", c, get.handsOut())
	}
}

// heldAsUnknownReads are the reviewed read rows on tools the rules hold only
// as unknown (no verb any rule knows, so unknown is closed): a row only
// raises, so each stays held and asks as before. They're listed so a person
// sees each one: a new one, or one that leaves, fails this test until the
// list says so. Each takes its own decision (does its answer hand anything
// out?), after which its row changes and it leaves the list.
var heldAsUnknownReads = []string{}

// Test 7 (design/class-by-kind.md): a reviewed kind read on a tool the rules
// hold as unknown keeps it held as unknown, asking as today, and every such
// row is on the list.
func TestAReadRowOnAToolHeldAsUnknownIsListed(t *testing.T) {
	if err := ClassTablesErr(); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.ReadDir(classFiles, "classes")
	var found []string
	for _, e := range entries {
		raw, _ := fs.ReadFile(classFiles, "classes/"+e.Name())
		var tb ClassTable
		if err := json.Unmarshal(raw, &tb); err != nil {
			t.Fatal(e.Name(), err)
		}
		for _, tool := range tb.Tools {
			if tool.Kind != string(ClassRead) {
				continue
			}
			ct := ClassedTool{App: tb.App, Name: tool.Name, ReadOnly: true}
			if _, unknown := ruleClassBy(ct); !unknown {
				continue
			}
			if tool.Looks != nil {
				// Its row says which vendor call it makes: a read on one of
				// planque's grants (onlyLooksAt), and held as unknown anywhere else.
				if c, by := ClassifyBy(ct); c != ClassIrreversible || by != ClassByUnknown {
					t.Errorf("%s %s, not on one of planque's grants: %s by %q", tb.App, tool.Name, c, by)
				}
				ct.Planque = true
				if c, by := ClassifyBy(ct); c != ClassRead || by != "" {
					t.Errorf("%s %s: %s by %q, want the read its row says", tb.App, tool.Name, c, by)
				}
				continue
			}
			found = append(found, tb.App+" "+tool.Name)
			if c, by := ClassifyBy(ct); c != ClassIrreversible || by != ClassByUnknown {
				t.Errorf("%s %s: its read row made it %s by %q; a row only raises, so it stays irreversible by unknown", tb.App, tool.Name, c, by)
			}
		}
	}
	slices.Sort(found)
	want := slices.Clone(heldAsUnknownReads)
	slices.Sort(want)
	if !slices.Equal(found, want) {
		t.Errorf("reviewed read rows on tools held as unknown:\n got %q\nwant %q", found, want)
	}
}

// The reads that were held only as unknown, each reviewed by what its answer
// carries: none answers a credential or a link that opens with no sign-in. A
// reviewed irreversible row clears unknown, so each is irreversible from the
// table, known, and answered by a Card's count, not asked every call. A row
// dropped leaves its tool held as unknown again.
var reviewedHeldReads = []string{
	"gmail GMAIL_SETTINGS_GET_IMAP", "gmail GMAIL_SETTINGS_GET_POP", "gmail GMAIL_WHO_AM_I",
	"shopify SHOPIFY_GRAPH_QL_SCHEMA", "shopify SHOPIFY_QUERY_EVENTS_COUNT", "shopify SHOPIFY_QUERY_PRODUCT_DUPLICATE_JOB",
	"shopify SHOPIFY_RECEIVE_A_SINGLE_FULFILLMENT", "shopify SHOPIFY_RETRIEVES_A_LIST_OF_PRICE_RULES", "shopify SHOPIFY_RUN_ANALYTICS_QUERY",
	"slack SLACK_ADMIN_CONVERSATIONS_SEARCH", "slack SLACK_API_TEST", "slack SLACK_ASSISTANT_SEARCH_CONTEXT",
	"slack SLACK_ASSISTANT_SEARCH_INFO", "slack SLACK_SCIM_GET_CONFIG", "slack SLACK_TEST_AUTH", "slack SLACK_WHO_AM_I",
	"slackbot SLACKBOT_TEST_AUTH",
	"googlesuper GOOGLESUPER_PRESENTATIONS_GET", "googlesuper GOOGLESUPER_PRESENTATIONS_PAGES_GET",
}

func TestTheReadsHeldAsUnknownAreReviewedIrreversible(t *testing.T) {
	if len(reviewedHeldReads) != 19 {
		t.Fatalf("%d reviewed held reads, want 19", len(reviewedHeldReads))
	}
	for _, e := range reviewedHeldReads {
		app, name, _ := strings.Cut(e, " ")
		tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", e, c, by)
		}
		if !tool.ClassRecord().Known {
			t.Errorf("%s: not known, though review says what it does", e)
		}
		if tool.handsOut() {
			t.Errorf("%s: asks every call, though its answer hands out nothing", e)
		}
	}
}
