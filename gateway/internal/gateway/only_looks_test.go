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
	if err := withTables(t, map[string]string{"acme.json": `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_LIST_ISSUES_BY_TEAM_ID", "ACME_CHECK_MOVE_BATCH", "ACME_LIST_PAYMENTS"]},
		"tools": [{"name": "ACME_CHECK_MOVE_BATCH", "class": "irreversible", "kind": "irreversible", "why": "Held."}],
		"hands_out_when": [{"arguments": ["expand"], "names": ["payload"], "hands_out": "credential", "why": "Its answer then holds the key."}]}`}); err != nil {
		t.Fatal(err)
	}
	on := func(name string) Tool {
		u := testPlanque + "/mcp/t1/grt_1"
		return Tool{Name: name, VendorTool: name, App: "acme", ReadOnly: true, Mode: ModeRelay, UpstreamURL: u, Audience: u}
	}
	for _, name := range []string{"ACME_LIST_ISSUES_BY_TEAM_ID", "ACME_CHECK_MOVE_BATCH", "ACME_LIST_PAYMENTS"} {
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
// Attack: a tool that hands out a link is put on the list, and its row is passed over
// Refused: the tables don't load, and the gateway doesn't start
func TestAListOfLooksCantContradictARow(t *testing.T) {
	row := func(r string) string {
		return `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_GET_X"]}, "tools": [` + r + `]}`
	}
	for why, table := range map[string]string{
		"hands out a link": row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "hands_out", "hands_out": "link"}`),
		"money":            row(`{"name": "ACME_GET_X", "class": "money", "kind": "money"}`),
		"a delete":         row(`{"name": "ACME_GET_X", "class": "delete", "kind": "delete"}`),
		"a draft":          row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible", "draft": true}`),
		"a condition":      row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible", "condition": {"argument": "mode", "equals": "x", "then": "write"}}`),
		"twice":            `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": ["ACME_GET_X", "ACME_GET_X"]}, "tools": []}`,
		"no reading said":  `{"app": "acme", "only_looks": {"read": " ", "tools": ["ACME_GET_X"]}, "tools": []}`,
		"no tool":          `{"app": "acme", "only_looks": {"read": "Read on a day.", "tools": []}, "tools": []}`,
	} {
		if err := withTables(t, map[string]string{"acme.json": table}); err == nil || !strings.Contains(err.Error(), "only_looks") {
			t.Errorf("%s: %v, want the tables refused", why, err)
		}
	}
	if err := withTables(t, map[string]string{"acme.json": row(`{"name": "ACME_GET_X", "class": "irreversible", "kind": "irreversible"}`)}); err != nil {
		t.Errorf("a row that only held it: %v", err)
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
		"billed each time":            {"GOOGLESUPER_GEOCODING_API", "GOOGLESUPER_NEARBY_SEARCH", "GOOGLESUPER_TEXT_SEARCH", "GOOGLESUPER_COMPUTE_ROUTE_MATRIX", "GOOGLESUPER_AUTOCOMPLETE", "CLAY_CONTINUE_SEARCH"},
		"a query the caller writes":   {"SUPABASE_RUN_READ_ONLY_QUERY", "SUPABASE_INVOKE_READ_ONLY_FUNCTION", "SALESFORCE_RUN_SOQL_QUERY", "SALESFORCE_TOOLING_QUERY"},
		"it starts an export":         {"ZENDESK_CREATE_SUSPENDED_TICKETS_EXPORT", "FRESHDESK_EXPORT_CONTACTS", "INTERCOM_CREATE_DATA_EXPORT", "ZOHO_EXPORT_AUDIT_LOGS", "MAILCHIMP_ADD_EXPORT"},
		"its answer is the way in":    {"SUPABASE_GET_PROJECT_API_KEYS", "STRIPE_LIST_FILE_LINKS", "DROPBOX_GET_COPY_REFERENCE", "AGENT_MAIL_GET_API_KEY", "PIPEDRIVE_REQUEST_AUTHORIZATION", "SALESFORCE_SOBJECT_USER_PASSWORD"},
		"its text can carry a way in": {"NOTION_GET_PAGE_MARKDOWN", "ZENDESK_GET_TICKET_COMMENTS", "HUBSPOT_BATCH_READ_WORKFLOWS"},
		"to be read again":            {"HUBSPOT_GET_CRM_EXPORT_STATUS", "INTERCOM_DOWNLOAD_DATA_EXPORT", "INTERCOM_EXPORT_WORKFLOW", "ZOHO_GET_AUDIT_LOG_EXPORT", "GITHUB_GET_DETAILS_ABOUT_A_CODESPACE_EXPORT", "DISCORDBOT_INVITE_RESOLVE", "EXCEL_RESOLVE_SHARED_WORKBOOK", "DROPBOX_GET_SHARED_LINK_METADATA"},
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
	want := map[string]int{"only looks": 458, "only looks, as its row says": 143, "only looks, at who may get in": 84}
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
}
