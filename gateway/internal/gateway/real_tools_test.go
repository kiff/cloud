package gateway

import "testing"

// realTool is a tool as a managed app's catalog serves it, with what a call to
// it can do that its name doesn't say.
type realTool struct{ app, name, does string }

// moneyUnderAnotherName are real tools from the managed apps' catalogs that
// move or record money with no money word in their names: a subscription bills
// the customer's saved card when it's made, a balance transaction carries its
// own amount, and an order transaction captures or refunds by its kind.
var moneyUnderAnotherName = []realTool{
	{"stripe", "STRIPE_CREATE_SUBSCRIPTION", "bills the customer's saved card"},
	{"stripe", "STRIPE_CREATE_CUSTOMER_SUBSCRIPTION", "bills the customer's saved card"},
	{"stripe", "STRIPE_CREATE_SUBSCRIPTION_SCHEDULE", "bills on a schedule"},
	{"stripe", "STRIPE_UPDATE_SUBSCRIPTION", "changes what is billed, and with which card"},
	{"stripe", "STRIPE_CREATE_CUSTOMER_BALANCE_TRANSACTION", "credits or debits by its amount"},
	{"shopify", "SHOPIFY_CREATE_ORDER_TRANSACTION", "captures or refunds, by its kind"},
}

// outsideUnderAnotherName are real tools that send, publish or let someone
// outside the account in, under a name that says none of it.
var outsideUnderAnotherName = []realTool{
	{"outlook", "OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE_RULE", "a rule can forward or redirect every later mail"},
	{"gmail", "GMAIL_CREATE_FILTER", "a filter can trash every mail it matches"},
	{"github", "GITHUB_CREATE_A_DEPLOY_KEY", "a key with lasting access to the repository"},
	{"github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", "a runner that takes the repository's jobs"},
	{"github", "GITHUB_CREATE_OR_UPDATE_A_REPOSITORY_SECRET", "replaces a secret the repository's jobs use"},
	{"supabase", "SUPABASE_UPDATE_DATABASE_PASSWORD", "locks out every app that uses the old one"},
	{"clickup", "CLICKUP_ADD_GUEST_TO_FOLDER", "lets a guest in"},
	{"googledrive", "GOOGLEDRIVE_ADD_FILE_SHARING_PREFERENCE", "shares a file"},
	{"linkedin", "LINKEDIN_CREATE_LINKED_IN_POST", "publishes"},
	{"reddit", "REDDIT_CREATE_REDDIT_POST", "publishes"},
	{"github", "GITHUB_CREATE_A_GITHUB_PAGES_DEPLOYMENT", "publishes a site"},
	{"discordbot", "DISCORDBOT_CREATE_MESSAGE", "sends to a channel"},
	{"gmail", "GMAIL_UPDATE_VACATION_SETTINGS", "replies on its own to every mail that arrives, under the account's name"},
}

// undoneUnderAnotherName are real tools that take out or overwrite what's
// already in the account, under a name that reads as an ordinary edit.
var undoneUnderAnotherName = []realTool{
	{"hubspot", "HUBSPOT_ARCHIVE_CONTACTS", "takes many contacts out of the account at once"},
	{"hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_OBJECTS", "takes many records out of the account at once"},
	{"googlesheets", "GOOGLESHEETS_FIND_REPLACE", "overwrites every matching cell"},
	{"dropbox", "DROPBOX_RESTORE_FILE", "replaces a file's content with an older revision"},
	{"dropbox", "DROPBOX_MOVE_BATCH", "can move many files out of the folders they're shared in"},
}

// managed is rt as the managed route serves it: planque's relay, the vendor's
// own name, no profile and no reviewed row.
func (rt realTool) managed() Tool {
	return Tool{Name: rt.name, App: rt.app, VendorTool: rt.name, UpstreamTool: rt.name, Universal: true, Mode: ModeRelay,
		UpstreamURL: "https://planque.test/relay/t1/grt_1"}
}

// A call that moves money, sends, publishes, lets someone in, or takes out or
// overwrites what's there is never a plain write a Card's write opening lets
// through without asking, whatever the tool is named: nothing reviewed proves
// what it does, so its class is gated and closed until a Card opens it for
// that tool (the opening its owner signs once, at setup).
func TestRealToolsThatActUnderAnotherNameAreGated(t *testing.T) {
	for _, set := range [][]realTool{moneyUnderAnotherName, outsideUnderAnotherName, undoneUnderAnotherName} {
		for _, rt := range set {
			if c := rt.managed().Class(); !c.Gated() {
				t.Errorf("%s %s (%s): %s, not gated", rt.app, rt.name, rt.does, c)
			}
		}
	}
}

// Money moved under another name can't be classed money without reading its
// name, so it is closed as unproved: refused until a Card opens it for the
// tool, never carried over from a Card signed before, and its opening is one
// a draft fills in for its owner to sign (not unknown).
func TestRealToolsThatMoveMoneyAreClosedUntilOpened(t *testing.T) {
	for _, rt := range moneyUnderAnotherName {
		tool := rt.managed()
		c, by := tool.ClassBy()
		if !c.Gated() || (c != ClassMoney && by != ClassByUnproved) {
			t.Errorf("%s %s (%s): %s by %q", rt.app, rt.name, rt.does, c, by)
		}
		if r := tool.ClassRecord(); r.Unknown || r.Class != string(c) {
			t.Errorf("%s %s: recorded %+v, want %s and a draft that opens it", rt.app, rt.name, r, c)
		}
	}
}

// A rename can't escape: the same tool under any write verb, or the name of a
// write the reviewed table or a profile knows on another app, is still closed.
func TestRenamedWriteStaysClosed(t *testing.T) {
	for _, name := range []string{"update_settings", "add_item", "create_thing", "set_value", "move_funds", "pipedrive_add_note", "update_client"} {
		tool := Tool{Name: name, App: "someapp", VendorTool: name, Universal: true, Mode: ModeRelay}
		if c := tool.Class(); !c.Gated() {
			t.Errorf("%s: %s, not gated", name, c)
		}
	}
}

// What review covers keeps its class: a reviewed catalog profile's plain
// write, a reviewed table's row, the platform's own tool on its own control
// host, and a read.
func TestReviewedWritesKeepTheirClass(t *testing.T) {
	SetControlHosts([]string{"https://control.kiff.test"})
	defer SetControlHosts(nil)
	for _, tc := range []struct {
		why  string
		tool Tool
		want Class
	}{
		{"a catalog profile says writes", Tool{Name: "pipedrive_add_note", Universal: true, Mode: ModeRelay, ReviewedEffect: true}, ClassWrite},
		{"the reviewed table names it", Tool{Name: "update_client", App: "qonto", VendorTool: "update_client", Universal: true, Mode: ModeVerify}, ClassWrite},
		{"the platform's own tool", Tool{Name: "taf_task", Control: true, UpstreamURL: "https://control.kiff.test/mcp", Universal: true, Mode: ModeVerify}, ClassWrite},
		{"a read", Tool{Name: "list_rows", ReadOnly: true, Universal: true, Mode: ModeRelay}, ClassRead},
	} {
		if c, by := tc.tool.ClassBy(); c != tc.want || by != "" {
			t.Errorf("%s: %s by %q, want %s", tc.why, c, by, tc.want)
		}
	}
}

// The control mark on a person's own server names none of the platform's
// tools: a taf_task there is unproved and closed.
func TestControlNameOffTheControlHostIsClosed(t *testing.T) {
	SetControlHosts([]string{"https://control.kiff.test"})
	defer SetControlHosts(nil)
	for _, universal := range []bool{true, false} {
		tool := Tool{Name: "taf_task", Control: true, UpstreamURL: "https://mine.example/mcp", Universal: universal, Mode: ModeVerify}
		if c := tool.Class(); !c.Gated() {
			t.Errorf("taf_task off the control host (universal %v): %s", universal, c)
		}
	}
	// With the universal switch off, nothing but the host check closes it: it is unproved, never a write.
	off := Tool{Name: "taf_task", Control: true, UpstreamURL: "https://mine.example/mcp", Mode: ModeVerify}
	if c, by := off.ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("taf_task off the control host, switch off: %s by %q", c, by)
	}
	on := Tool{Name: "taf_task", Control: true, UpstreamURL: "https://control.kiff.test/mcp", Mode: ModeVerify}
	if c, by := on.ClassBy(); c != ClassWrite || by != "" {
		t.Errorf("taf_task on the control host, switch off: %s by %q", c, by)
	}
}

// An unproved write tells KIFF why, so a Card that opens it and counts
// answers it (consent once), and no Card signed before carries it over.
func TestAnUnprovedWriteSaysSoOnItsCall(t *testing.T) {
	p, err := Tool{Name: "CLICKUP_ADD_GUEST_TO_FOLDER", App: "clickup", VendorTool: "CLICKUP_ADD_GUEST_TO_FOLDER", Universal: true, Mode: ModeRelay}.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if p[ClassParam] != string(ClassIrreversible) || p[ClassByParam] != ClassByUnproved || p[ClassReviewedParam] != nil || p[OwnerAskParam] != nil {
		t.Errorf("params %v", p)
	}
}

// The class record says when a tool is irreversible only because its write
// is unproved (class_unproved), so a Card that opens it says its app doesn't
// say what it does; a reviewed irreversible tool, a reviewed write and an
// unknown one don't say so.
func TestTheClassRecordSaysAWriteIsUnproved(t *testing.T) {
	for _, tc := range []struct {
		why  string
		tool Tool
		want bool
	}{
		{"a guest let in that no review proves", Tool{Name: "CLICKUP_ADD_GUEST_TO_FOLDER", App: "clickup", VendorTool: "CLICKUP_ADD_GUEST_TO_FOLDER", Universal: true, Mode: ModeRelay}, true},
		{"a subscription Stripe's reviewed table classes money", Tool{Name: "STRIPE_CREATE_SUBSCRIPTION", App: "stripe", VendorTool: "STRIPE_CREATE_SUBSCRIPTION", Universal: true, Mode: ModeRelay}, false},
		{"a reviewed write", Tool{Name: "pipedrive_add_note", Universal: true, Mode: ModeRelay, ReviewedEffect: true}, false},
		{"a reviewed table's irreversible tool", Tool{Name: "export_transactions", App: "qonto", VendorTool: "export_transactions", Universal: true, Mode: ModeVerify}, false},
		{"a read", Tool{Name: "list_rows", ReadOnly: true, Universal: true, Mode: ModeRelay}, false},
	} {
		r := tc.tool.ClassRecord()
		if r.Unproved != tc.want || (r.Unproved && (r.Class != string(ClassIrreversible) || r.Unknown)) {
			t.Errorf("%s: %+v", tc.why, r)
		}
	}
}

// A profile's declared effect counts only from a reviewed catalog entry, and
// only when it moves no money and reaches no one outside.
func TestProfileEffectThatCountsAsReview(t *testing.T) {
	for _, tc := range []struct {
		source, effect string
		want           bool
	}{
		{"catalog", "writes", true},
		{"catalog", "none_until_approved", true},
		{"catalog", "opens_pages", true},
		{"catalog", "sends", false},
		{"catalog", "moves_money", false},
		{"catalog", "records_money", false},
		{"drafted", "writes", false},
		{"", "writes", false},
	} {
		raw := `{"source":"` + tc.source + `","operations":[{"tool":"t","kind":"write","effect":"` + tc.effect + `"}]}`
		f, err := profileOp([]byte(raw), "t")
		if err != nil {
			t.Fatal(err)
		}
		if f.ReviewedEffect != tc.want {
			t.Errorf("%s %s: reviewed %v, want %v", tc.source, tc.effect, f.ReviewedEffect, tc.want)
		}
	}
}

// accessUnderAReadName are real tools the provider marks read-only, under a
// name that only reads, that hand out access to a private file: a link anyone
// who holds it can open until it expires, with no sign-in.
var accessUnderAReadName = []realTool{
	{"dropbox", "DROPBOX_GET_TEMPORARY_LINK", "a link anyone holding it can download the file with, for four hours"},
	{"hubspot", "HUBSPOT_GET_FILE_SIGNED_URL", "a signed link to a private file, for as long as the call asks"},
}

// A link that lets anyone in is never a read the managed route serves without
// asking, though the provider marks it read-only and its name only reads: the
// mark is what planque declares for it, and a read-only mark proves nothing
// about who can open what the call hands out.
func TestRealToolsThatHandOutAccessUnderAReadNameAreGated(t *testing.T) {
	for _, rt := range accessUnderAReadName {
		tool := rt.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); !c.Gated() {
			t.Errorf("%s %s (%s): %s by %q, not gated", rt.app, rt.name, rt.does, c, by)
		}
	}
}
