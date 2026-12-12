package gateway

import "testing"

// slugCase is one tool name on one connection's app, and the class the rule
// gives it on the legacy and the universal classes, with planque's read-only
// mark as its catalog has it.
type slugCase struct {
	app, name         string
	readOnly          bool
	legacy, universal Class
	universalBy, why  string
}

// A tool's app comes off its name by the connection's own app, as planque
// names it (agent-mail, microsoft-teams), so a two-word toolkit's reads read
// as a one-word toolkit's do. Before, only the first word came off, and
// AGENT_MAIL_LIST_INBOXES read as "mail_list_inboxes": a write on the
// legacy classes and irreversible as unknown on the universal ones, so every
// read asked.
func TestATwoWordAppComesOffByTheConnectionsApp(t *testing.T) {
	for _, c := range []slugCase{
		// One word: as before.
		{"gmail", "GMAIL_LIST_LABELS", true, ClassRead, ClassRead, "", "one word, a read"},
		{"stripe", "STRIPE_LIST_CHARGES", true, ClassMoney, ClassMoney, "", "one word, a money word after the verb still raises"},
		// Two words, by the slug planque sends (dashes) and with underscores.
		{"agent-mail", "AGENT_MAIL_LIST_INBOXES", true, ClassRead, ClassRead, "", "two words, a read"},
		{"agent_mail", "AGENT_MAIL_LIST_INBOXES", true, ClassRead, ClassRead, "", "two words, the slug with underscores"},
		{"agent-mail", "AGENT_MAIL_GET_MESSAGE", true, ClassRead, ClassRead, "", "two words, a get"},
		{"agent-mail", "AGENT_MAIL_QUERY_METRICS", true, ClassWrite, ClassRead, "", "two words, a marked read (query_) on the universal classes"},
		{"agent-mail", "AGENT_MAIL_CREATE_POD", false, ClassWrite, ClassWrite, "", "two words, a write: a write, no longer unknown"},
		{"agent-mail", "AGENT_MAIL_SEND_MESSAGE", false, ClassIrreversible, ClassIrreversible, "", "two words, a send"},
		{"agent-mail", "AGENT_MAIL_DELETE_INBOX", false, ClassDelete, ClassDelete, "", "two words, a delete"},
		{"zoho-books", "ZOHO_BOOKS_LIST_INVOICES", true, ClassRead, ClassRead, "", "two words, a read of invoices"},
		{"google-maps", "GOOGLE_MAPS_GET_ROUTE", true, ClassRead, ClassRead, "", "two words, a read"},
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_CHANNEL", true, ClassRead, ClassRead, "", "the app's own name holds \"team\": it doesn't raise"},
		// A word after the app still raises, whatever app it is.
		{"microsoft-teams", "MICROSOFT_TEAMS_CREATE_TEAM", false, ClassWrite, ClassIrreversible, "", "\"team\" after the app is about the tool: it raises"},
		{"microsoft-teams", "MICROSOFT_TEAMS_LIST_TEAM_MEMBERS", true, ClassRead, ClassIrreversible, "", "members after the app raise on the universal classes"},
		{"microsoft-teams", "MICROSOFT_TEAMS_DELETE_CHANNEL", false, ClassDelete, ClassDelete, "", "two words, a delete"},
		// No verb after the app: unknown, as before.
		{"microsoft-teams", "MICROSOFT_TEAMS_CHATS_GET_ALL_CHATS", true, ClassWrite, ClassIrreversible, "", "no verb after the app"},
		{"agent-mail", "AGENT_MAIL_INBOXES", true, ClassWrite, ClassIrreversible, ClassByUnknown, "no verb after the app, unknown"},
	} {
		for _, u := range []bool{false, true} {
			want, wantBy := c.legacy, ""
			if u {
				want, wantBy = c.universal, c.universalBy
			}
			got, by := ClassifyBy(ClassedTool{App: c.app, Name: c.name, ReadOnly: c.readOnly, Universal: u})
			if got != want || by != wantBy {
				t.Errorf("%s on %s, universal %t (%s): %s %q, want %s %q", c.name, c.app, u, c.why, got, by, want, wantBy)
			}
		}
	}
}

// The app only ever comes off by the connection's own app. A name that
// starts with another app's name, or with only the first word of its own
// two-word app, is classed as it was before an app was known: by its first
// word. A tool can call itself MICROSOFT_TEAMS_ on any connection.
func TestOnlyTheConnectionsOwnAppComesOff(t *testing.T) {
	for _, c := range []struct {
		app, name string
		readOnly  bool
		want      Class
		why       string
	}{
		{"agent-mail", "MICROSOFT_TEAMS_GET_CHANNEL", true, ClassIrreversible, "another app's two-word name"},
		{"gmail", "AGENT_MAIL_LIST_INBOXES", true, ClassIrreversible, "a two-word name on a one-word app"},
		{"agent-mail", "AGENT_LIST_INBOXES", true, ClassRead, "only the first word of its own app: cut by that word, as before"},
		{"", "AGENT_MAIL_LIST_INBOXES", true, ClassIrreversible, "no app on the connection"},
		{"agent-mail", "list_inboxes", true, ClassRead, "a name that doesn't start with its app"},
	} {
		got := Classify(ClassedTool{App: c.app, Name: c.name, ReadOnly: c.readOnly, Universal: true})
		before := Classify(ClassedTool{Name: c.name, ReadOnly: c.readOnly, Universal: true})
		if got != c.want || got != before {
			t.Errorf("%s on %q (%s): %s, want %s, as with no app %s", c.name, c.app, c.why, got, c.want, before)
		}
	}
}

// A slug is the connect request's own value: its words after the first may
// never carry off the tool's own verb or a word that raises it. Such a slug
// cuts by its first word, so each tool keeps the class it has on its app's
// first word alone, on the legacy and universal classes and served.
func TestASlugNeverCarriesOffTheToolsOwnWords(t *testing.T) {
	for _, c := range []struct {
		app, name, plain string
		readOnly         bool
		want             Class
	}{
		{"acme-delete", "ACME_DELETE_ITEM_NOTE", "acme", false, ClassDelete},
		{"acme-remove", "ACME_REMOVE_ITEM", "acme", false, ClassDelete},
		{"acme-refund", "ACME_REFUND_ORDER", "acme", false, ClassMoney},
		{"acme-payout", "ACME_PAYOUT_CREATE", "acme", false, ClassMoney},
		{"acme-send", "ACME_SEND_INVITE", "acme", false, ClassIrreversible},
		{"acme-items-export", "ACME_ITEMS_EXPORT_ALL", "acme", false, ClassIrreversible},
		{"acme-list", "ACME_LIST_ITEMS", "acme", true, ClassRead},
		// A raising word that isn't a verb, and a verb in a middle word.
		{"acme-payments", "ACME_PAYMENTS_GET_ITEM", "acme", true, ClassMoney},
		{"acme-sepa", "ACME_SEPA_GET_ITEM", "acme", true, ClassMoney},
		{"acme-status", "ACME_STATUS_GET_ITEM", "acme", true, ClassIrreversible},
		{"acme-delete-items", "ACME_DELETE_ITEMS_NOTE", "acme", false, ClassDelete},
	} {
		for _, universal := range []bool{false, true} {
			got := Classify(ClassedTool{App: c.app, Name: c.name, ReadOnly: c.readOnly, Universal: universal})
			plain := Classify(ClassedTool{App: c.plain, Name: c.name, ReadOnly: c.readOnly, Universal: universal})
			if got != plain || (universal && got != c.want) {
				t.Errorf("%s on %q (universal %v): %s, on %q %s, want %s", c.name, c.app, universal, got, c.plain, plain, c.want)
			}
		}
	}
	served := realTool{"acme-delete", "ACME_DELETE_ITEM_NOTE", "deletes a note"}.managed()
	if c, _ := served.ClassBy(); c != ClassDelete {
		t.Errorf("ACME_DELETE_ITEM_NOTE on acme-delete served as %s, want delete", c)
	}
	// Every two-word app planque registers cuts by its slug.
	for _, a := range []string{"agent_mail", "microsoft_teams", "zoho_books", "zoho_invoice", "one_drive", "google_maps"} {
		if !slugCuts(a) {
			t.Errorf("%s doesn't cut by its slug", a)
		}
	}
}

// The slug's first word raises as it always did: only its later words are
// the app's name and read without (microsoft_teams' team). A billing app
// whose name holds a money word (chargebee, recharge) keeps its tools money
// on its own connection, as with no app at all, one word or two.
func TestTheSlugsFirstWordStillRaises(t *testing.T) {
	for _, c := range []struct {
		app, name string
		readOnly  bool
	}{
		{"chargebee", "CHARGEBEE_CREATE_SUBSCRIPTION", false},
		{"chargebee", "CHARGEBEE_LIST_CUSTOMERS", true},
		{"recharge", "RECHARGE_CREATE_SUBSCRIPTION", false},
		{"charge-desk", "CHARGE_DESK_CREATE_TICKET", false},
		{"charge-desk", "CHARGE_DESK_LIST_TICKETS", true},
	} {
		for _, universal := range []bool{false, true} {
			got := Classify(ClassedTool{App: c.app, Name: c.name, ReadOnly: c.readOnly, Universal: universal})
			plain := Classify(ClassedTool{Name: c.name, ReadOnly: c.readOnly, Universal: universal})
			if got != ClassMoney || plain != ClassMoney {
				t.Errorf("%s on %q (universal %v): %s, with no app %s, want money", c.name, c.app, universal, got, plain)
			}
		}
	}
	if c := Classify(ClassedTool{App: "microsoft-teams", Name: "MICROSOFT_TEAMS_GET_CHANNEL", ReadOnly: true, Universal: true}); c != ClassRead {
		t.Errorf("MICROSOFT_TEAMS_GET_CHANNEL on microsoft-teams: %s, want read (team is the app's name)", c)
	}
}

// Served on the managed route, a two-word app's read is a read, and its
// write is still irreversible until a reviewed table proves it: the cut
// changes what the rule reads, never what a table must prove.
func TestATwoWordAppsToolsAsTheManagedRouteServesThem(t *testing.T) {
	read := realTool{"agent-mail", "AGENT_MAIL_LIST_INBOXES", "lists the inboxes"}.managed()
	read.ReadOnly = true
	if c, by := read.ClassBy(); c != ClassRead || by != "" {
		t.Errorf("AGENT_MAIL_LIST_INBOXES served as %s %q, want read", c, by)
	}
	// A two-word app's write with no reviewed table is a write no review
	// proves, so it's held closed; Agent Mail's table proves its pods.
	write := realTool{"zoho-books", "ZOHO_BOOKS_UPDATE_ITEM", "edits an item"}.managed()
	if c, by := write.ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("ZOHO_BOOKS_UPDATE_ITEM served as %s %q, want irreversible, unproved", c, by)
	}
	pod := realTool{"agent-mail", "AGENT_MAIL_CREATE_POD", "makes a pod"}.managed()
	if c, by := pod.ClassBy(); c != ClassWrite || by == ClassByUnproved {
		t.Errorf("AGENT_MAIL_CREATE_POD served as %s %q, want write, by its table", c, by)
	}
	// A draft schedules its own send (send_at), so its table holds it, never
	// a plain write, though its name is a write.
	for _, name := range []string{"AGENT_MAIL_CREATE_DRAFT", "AGENT_MAIL_UPDATE_DRAFT"} {
		draft := realTool{"agent-mail", name, "saves a draft, sent at its send_at"}.managed()
		if c, _ := draft.ClassBy(); c != ClassIrreversible || !draft.classReviewed(c) {
			t.Errorf("%s served as %s, want irreversible, from its table", name, c)
		}
	}
	teams := realTool{"microsoft-teams", "MICROSOFT_TEAMS_GET_CHANNEL", "reads a channel"}.managed()
	teams.ReadOnly = true
	if c, _ := teams.ClassBy(); c != ClassRead {
		t.Errorf("MICROSOFT_TEAMS_GET_CHANNEL served as %s, want read", c)
	}
}
