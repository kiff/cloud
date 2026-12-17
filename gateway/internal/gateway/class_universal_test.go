package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// The universal classes (the universal classes contract): on an account on
// KIFF_K4_UNIVERSAL, generic nouns raise, a read still needs two signals,
// and a tool no rule classes is irreversible, said so (ClassByUnknown).
func TestTheUniversalClasses(t *testing.T) {
	u := func(name string, readOnly bool) (Class, string) {
		return ClassifyBy(ClassedTool{Name: name, ReadOnly: readOnly, Universal: true})
	}
	for _, tc := range []struct {
		name     string
		readOnly bool
		want     Class
		by       string
	}{
		// Two signals make a read, whatever the name says; one never does.
		{"list_cards", true, ClassRead, ""},
		{"list_invoices", false, ClassWrite, ""},
		{"show_view", true, ClassRead, ""},
		// query_ is a read verb only beside the read-only mark; without it, no
		// verb at all: unknown and closed, never a write.
		{"OUTLOOK_QUERY_EMAILS", true, ClassRead, ""},
		{"query_rows", true, ClassRead, ""},
		{"OUTLOOK_QUERY_EMAILS", false, ClassIrreversible, ClassByUnknown},
		{"query_graphql", false, ClassIrreversible, ClassByUnknown},
		// The stronger class wins over a marked read verb, read-only or not.
		{"OUTLOOK_QUERY_AND_SEND", true, ClassIrreversible, ""},
		{"query_and_send", true, ClassIrreversible, ""},
		{"query_payments", true, ClassMoney, ""},
		{"query_users", true, ClassIrreversible, ""},
		// Another verb after query_ keeps the class main gives, never a read.
		{"query_delete_rows", true, ClassDelete, ""},
		{"query_and_update_rows", true, ClassIrreversible, ClassByUnknown},
		{"query_then_create_x", true, ClassIrreversible, ClassByUnknown},
		{"query_and_delete", true, ClassIrreversible, ClassByUnknown},
		{"OUTLOOK_QUERY_DELETE_ROWS", true, ClassIrreversible, ClassByUnknown},
		// readOnlyHint never lowers alone, and never lowers money.
		{"create_payment", true, ClassMoney, ""},
		{"refresh_balance", true, ClassIrreversible, ClassByUnknown},
		// Money nouns.
		{"create_transfer_request", false, ClassMoney, ""},
		{"create_card", false, ClassMoney, ""},
		{"create_sepa_mandate", false, ClassMoney, ""},
		{"update_direct_debit", false, ClassMoney, ""},
		{"add_beneficiary", false, ClassMoney, ""},
		{"create_payment_link", false, ClassMoney, ""},
		// People and access nouns.
		{"create_team", false, ClassIrreversible, ""},
		{"create_membership", false, ClassIrreversible, ""},
		{"update_member_role", false, ClassIrreversible, ""},
		{"add_bank_account", false, ClassIrreversible, ""},
		{"create_api_key", false, ClassIrreversible, ""},
		{"create_webhook", false, ClassIrreversible, ""},
		// A known write verb and nothing else: a write.
		{"create_client", false, ClassWrite, ""},
		{"update_client", false, ClassWrite, ""},
		// Unknown is closed: no annotation, no verb or noun a rule knows.
		{"do_thing", false, ClassIrreversible, ClassByUnknown},
		{"NOTION_DO_THING", false, ClassIrreversible, ClassByUnknown},
		{"post_message", false, ClassIrreversible, ClassByUnknown},
		// Raised by another step: not "unknown", so never carried over.
		{"send_client_invoice", false, ClassIrreversible, ""},
		{"delete_client", false, ClassDelete, ""},
		{"GMAIL_SEND_EMAIL", false, ClassIrreversible, ""},
		{"GMAIL_LIST_THREADS", true, ClassRead, ""},
		// The browser tools, by their exact names at the vendor (planque's vendor_tool): opening a page, reading one and the
		// checkout page are writes, whatever planque marks, never unknown and closed.
		// browse_act and browse_pay keep the rules' class.
		{"browse_open", false, ClassWrite, ""},
		{"browse_open", true, ClassWrite, ""},
		{"browse_checkout", false, ClassWrite, ""},
		{"browse_read", true, ClassWrite, ""},
		{"browse_read", false, ClassWrite, ""},
		{"browse_find", true, ClassWrite, ""},
		{"browse_find", false, ClassWrite, ""},
		{"browse_view", true, ClassWrite, ""},
		{"browse_view", false, ClassWrite, ""},
		{"browse_look", true, ClassWrite, ""},
		{"browse_look", false, ClassWrite, ""},
		{"browse_product", true, ClassWrite, ""},
		{"browse_product", false, ClassWrite, ""},
		{"browse_product_data", true, ClassWrite, ""},
		{"browse_product_data", false, ClassWrite, ""},
		// Another app's tool named for product data is no browser tool: planque's read is browse_product_data, inside
		// the browse_ names nothing else uses.
		{"product_data", true, ClassIrreversible, ClassByUnknown},
		{"product_data", false, ClassIrreversible, ClassByUnknown},
		{"browse_hand", true, ClassWrite, ""},
		{"browse_hand", false, ClassWrite, ""},
		{"browse_hand_result", true, ClassRead, ""},
		{"browse_hand_result", false, ClassWrite, ""},
		{"browse_hand_result_and_pay", true, ClassMoney, ""},
		{"browse_act", true, ClassIrreversible, ClassByUnknown},
		{"browse_pay", false, ClassMoney, ""},
		// Exact names only: a connection's suffixed name, another app's longer name that starts the same way, or a last
		// word that happens to be four letters, is no browser tool: unknown and closed, or raised by its own words.
		{"browse_open_aaa1", false, ClassIrreversible, ClassByUnknown},
		{"browse_open_wipe", false, ClassIrreversible, ClassByUnknown},
		{"browse_open_and_delete_account", true, ClassIrreversible, ClassByUnknown},
		{"browse_checkout_kill", false, ClassIrreversible, ClassByUnknown},
		{"browse_view_all_orders", true, ClassIrreversible, ClassByUnknown},
		{"browse_read_send", true, ClassIrreversible, ""},
		{"browse_read_card", true, ClassMoney, ""},
		{"browse_read_pay1", true, ClassMoney, ""},
		{"browse_read_and_forward", true, ClassIrreversible, ""},
		{"browse_read_x_pay", true, ClassMoney, ""},
		{"browse_scroll", true, ClassIrreversible, ClassByUnknown},
	} {
		if c, by := u(tc.name, tc.readOnly); c != tc.want || by != tc.by {
			t.Errorf("%s (read-only %v): %s %q, want %s %q", tc.name, tc.readOnly, c, by, tc.want, tc.by)
		}
	}
	// The money mark and the destructive hint are signals of their own.
	if c, by := ClassifyBy(ClassedTool{Name: "do_thing", Money: true, Universal: true}); c != ClassMoney || by != "" {
		t.Errorf("money mark: %s %q", c, by)
	}
	if c, by := ClassifyBy(ClassedTool{Name: "do_thing", Destructive: true, Universal: true}); c != ClassIrreversible || by != "" {
		t.Errorf("destructive hint: %s %q", c, by)
	}
	// A pinned operation that raises is a signal too.
	if c, by := ClassifyBy(ClassedTool{Name: "stripe_api_write", Operation: "PostInvoicesInvoiceVoid", Universal: true}); c != ClassIrreversible || by != "" {
		t.Errorf("pinned void: %s %q", c, by)
	}
	// Off the universal classes, nothing changes: today's rules.
	for name, want := range map[string]Class{"do_thing": ClassWrite, "create_team": ClassWrite, "add_beneficiary": ClassWrite, "show_view": ClassWrite} {
		if c, by := ClassifyBy(ClassedTool{Name: name, ReadOnly: name == "show_view"}); c != want || by != "" {
			t.Errorf("%s off the switch: %s %q, want %s", name, c, by, want)
		}
	}
}

// No tool classes lower under the universal rule than under today's
// rules or Qonto's reviewed table, with the table or without it. A row that
// hands out access is the exception without the table: no name says a read
// answers a link, so only the table raises it (qonto_link_reads_test.go pins
// each), and without the table it's held to today's rules without the table.
func TestTheUniversalClassesNeverLowerQonto(t *testing.T) {
	raw, err := os.ReadFile("classes/qonto.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Tools []struct {
			Name     string `json:"name"`
			Class    Class  `json:"class"`
			HandsOut string `json:"hands_out"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, tool := range f.Tools {
		ro := tool.Class == ClassRead
		today := Classify(ClassedTool{App: "qonto", Name: tool.Name, ReadOnly: ro})
		for _, app := range []string{"qonto", ""} {
			got := Classify(ClassedTool{App: app, Name: tool.Name, ReadOnly: ro, Universal: true})
			if app == "" && tool.HandsOut != "" {
				if rules := Classify(ClassedTool{Name: tool.Name, ReadOnly: ro}); classRank[got] < classRank[rules] {
					t.Errorf("%s (no table): universal %s, today's rules %s", tool.Name, got, rules)
				}
				continue
			}
			if classRank[got] < classRank[tool.Class] || classRank[got] < classRank[today] {
				t.Errorf("%s (app %q): universal %s, table %s, today %s", tool.Name, app, got, tool.Class, today)
			}
		}
	}
}

// A call carries ClassByUnknown only when it's irreversible by "unknown"
// alone; the parameters an agent sends never set it.
func TestACallSaysWhenItsClassIsUnknownAlone(t *testing.T) {
	unknown := Tool{Name: "do_thing_q1", UpstreamTool: "do_thing", Universal: true}
	p, err := unknown.params(map[string]any{ClassByParam: "nothing"})
	if err != nil {
		t.Fatal(err)
	}
	if p[ClassParam] != "irreversible" || p[ClassByParam] != ClassByUnknown {
		t.Errorf("unknown: %v", p)
	}
	for _, tool := range []Tool{
		{Name: "send_x", UpstreamTool: "send_client_invoice", Universal: true},
		{Name: "create_client_q1", UpstreamTool: "create_client", Universal: true},
		{Name: "do_thing_q1", UpstreamTool: "do_thing"},
	} {
		p, err := tool.params(map[string]any{ClassByParam: ClassByUnknown})
		if err != nil {
			t.Fatal(err)
		}
		// An unproved write says so (ClassByUnproved); never what the agent sent.
		if by, ok := p[ClassByParam]; ok && by != ClassByUnproved {
			t.Errorf("%s: %v", tool.UpstreamTool, p)
		}
	}
	// A reviewed condition that lowers the call (a draft invoice) drops it.
	draft := Tool{Name: "create_client_invoice_q1", UpstreamTool: "create_client_invoice", App: "qonto", Universal: true}
	if c, _, by := draft.CallClassBy(map[string]any{"status": "draft"}); c != ClassWrite || by != "" {
		t.Errorf("a draft invoice: %s %q", c, by)
	}
}

// Every account is on the universal classes, with no list to name it.
func TestEveryAccountIsOnTheUniversalClasses(t *testing.T) {
	for _, tenant := range []string{"t_a", "t_new", ""} {
		if !UniversalFor(tenant) {
			t.Errorf("%q is off the universal classes", tenant)
		}
	}
}

// No browser tool gives an amount, read-only mark or not, since each opens the page at its address: a browser pay is
// counted by its checkout's signed read instead. Only a read-only tool that is no browser tool checks an amount.
func TestNoBrowserToolGivesAnAmount(t *testing.T) {
	pay := Tool{Name: "browse_pay_aaa1", VendorTool: "browse_pay"}
	for _, c := range []struct {
		t, read Tool
		want    bool
	}{
		{pay, Tool{Name: "browse_checkout_aaa1", VendorTool: "browse_checkout"}, false},
		{pay, Tool{Name: "browse_checkout_aaa1", VendorTool: "browse_checkout", ReadOnly: true}, false},
		{Tool{Name: "pay_s", UpstreamTool: "browse_pay"}, Tool{Name: "checkout_s", UpstreamTool: "browse_checkout"}, false},
		{pay, Tool{Name: "browse_read_aaa1", VendorTool: "browse_read", ReadOnly: true}, false},
		{pay, Tool{Name: "browse_open_aaa1", VendorTool: "browse_open"}, false},
		{pay, Tool{Name: "order_details", ReadOnly: true}, true},
		{Tool{Name: "refund", VendorTool: "refund"}, Tool{Name: "order_details", ReadOnly: true}, true},
		{Tool{Name: "refund", VendorTool: "refund"}, Tool{Name: "update_order"}, false},
	} {
		if got := checksAmount(c.t, c.read); got != c.want {
			t.Errorf("%s ← %s: %v, want %v", c.t.classedName(), c.read.classedName(), got, c.want)
		}
	}
}

// A managed app's tool registered under its connector's alias is classed by the provider's own name when its name is
// that exact slug: the name, hashed with the toolkit, gives back the alias. Any other name leaves the alias, unknown
// and closed, so a name nobody proved never lowers a class.
func TestAToolUnderItsConnectorsAliasIsClassedByTheSlugTheAliasHashes(t *testing.T) {
	alias := func(kit, slug string) string {
		sum := sha256.Sum256([]byte(kit + "\n" + slug))
		return "connector_" + hex.EncodeToString(sum[:16])
	}
	query, send := alias("outlook", "OUTLOOK_QUERY_EMAILS"), alias("outlook", "OUTLOOK_SEND_EMAIL")
	// The connector's own vector for the same tool: its alias format changing breaks this.
	if query != "connector_adf1f1a80dfed71385c386229385d7a8" {
		t.Fatalf("alias of (outlook, OUTLOOK_QUERY_EMAILS): %s", query)
	}
	for _, c := range []struct {
		name string
		tool Tool
		want Class
		by   string
	}{
		{"its slug, its app", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: query, App: "outlook", ReadOnly: true, Universal: true}, ClassRead, ""},
		{"its slug, no app named", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: query, ReadOnly: true, Universal: true}, ClassRead, ""},
		{"its slug, an app named otherwise", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: query, App: "microsoft-outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
		{"another app's slug on this app", Tool{Name: "GMAIL_FETCH_EMAILS", UpstreamTool: "GMAIL_FETCH_EMAILS", VendorTool: alias("gmail", "GMAIL_FETCH_EMAILS"), App: "outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
		{"its slug in lower case", Tool{Name: "outlook_get_message", UpstreamTool: "outlook_get_message", VendorTool: alias("outlook", "OUTLOOK_GET_MESSAGE"), App: "outlook", ReadOnly: true, Universal: true}, ClassRead, ""},
		{"a second registration's suffix", Tool{Name: "OUTLOOK_QUERY_EMAILS_5vjs", UpstreamTool: "OUTLOOK_QUERY_EMAILS_5vjs", VendorTool: query, App: "outlook", ReadOnly: true, Universal: true}, ClassRead, ""},
		{"a suffix on a send's alias", Tool{Name: "OUTLOOK_SEND_EMAIL_5vjs", UpstreamTool: "OUTLOOK_SEND_EMAIL_5vjs", VendorTool: send, App: "outlook", Universal: true}, ClassIrreversible, "verb"},
		{"a draft by its slug: a write the app's table proves", Tool{Name: "OUTLOOK_CREATE_DRAFT_REPLY", UpstreamTool: "OUTLOOK_CREATE_DRAFT_REPLY", VendorTool: alias("outlook", "OUTLOOK_CREATE_DRAFT_REPLY"), App: "outlook", Universal: true}, ClassWrite, ""},
		{"a write the app's table doesn't list: no review proves it, closed", Tool{Name: "OUTLOOK_CREATE_TODO_LIST", UpstreamTool: "OUTLOOK_CREATE_TODO_LIST", VendorTool: alias("outlook", "OUTLOOK_CREATE_TODO_LIST"), App: "outlook", Universal: true}, ClassIrreversible, ClassByUnproved},
		{"a send by its slug: a known verb", Tool{Name: "OUTLOOK_SEND_EMAIL", UpstreamTool: "OUTLOOK_SEND_EMAIL", VendorTool: send, App: "outlook", Universal: true}, ClassIrreversible, "verb"},
		{"a read's name on a send's alias", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: send, App: "outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
		{"a name the asker chose", Tool{Name: "find_emails", UpstreamTool: "find_emails", VendorTool: query, App: "outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
		{"another toolkit's hash", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: alias("gmail", "OUTLOOK_QUERY_EMAILS"), App: "outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
		{"not an alias", Tool{Name: "OUTLOOK_QUERY_EMAILS", UpstreamTool: "OUTLOOK_QUERY_EMAILS", VendorTool: "connector_" + query[len(query)-8:], App: "outlook", ReadOnly: true, Universal: true}, ClassIrreversible, ClassByUnknown},
	} {
		got, by := c.tool.ClassBy()
		if got != c.want || (c.by == ClassByUnknown) != (by == ClassByUnknown) {
			t.Errorf("%s: %s (%q), want %s (%q)", c.name, got, by, c.want, c.by)
		}
	}
	// A vendor tool that isn't an alias is classed as it is, whatever the name says.
	if c := (Tool{Name: "send_x", VendorTool: "list_clients", ReadOnly: true, Universal: true}).Class(); c != ClassRead {
		t.Errorf("a vendor tool by its own name: %s", c)
	}
}

// planque's product read without a browser is browse_product_data, so another app's own tool named product_data (it
// could change a shop's product data) keeps "unknown is closed": its calls ask the owner every time, whatever a Card
// counts.
func TestAnotherAppsProductDataStillAsksEveryCall(t *testing.T) {
	for _, name := range []string{"product_data", "PRODUCT_DATA"} {
		tool := Tool{Name: name, UpstreamTool: name, App: "acme-shop", Universal: true}
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v, %s=%v)", name, ClassParam, p[ClassParam], ClassByParam, p[ClassByParam])
		}
	}
}
