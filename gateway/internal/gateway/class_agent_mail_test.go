package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

type agentMailTable struct {
	App   string `json:"app"`
	Tools []struct {
		Name  string `json:"name"`
		Class Class  `json:"class"`
		Why   string `json:"why"`
	} `json:"tools"`
}

func readAgentMailTable(t *testing.T) agentMailTable {
	t.Helper()
	raw, err := os.ReadFile("classes/agent-mail.json")
	if err != nil {
		t.Fatal(err)
	}
	var f agentMailTable
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// agentMailMarkedRead are the tools planque's catalog marks read-only (46 of
// 93): the read_only planque sends, which stands in for the vendor's hint.
// Some are not reads in the table: a read that hands out a link or secret,
// and one whose name the rule doesn't read as a read.
var agentMailMarkedRead = []string{
	"AGENT_MAIL_BATCH_GET_MESSAGES", "AGENT_MAIL_GET_AGENDA", "AGENT_MAIL_GET_API_KEY",
	"AGENT_MAIL_GET_CALENDAR", "AGENT_MAIL_GET_CALENDAR_EVENT", "AGENT_MAIL_GET_CURRENT_IDENTITY",
	"AGENT_MAIL_GET_DOMAIN", "AGENT_MAIL_GET_DOMAIN_SETUP_LINK", "AGENT_MAIL_GET_DOMAIN_ZONE_FILE",
	"AGENT_MAIL_GET_DRAFT", "AGENT_MAIL_GET_DRAFT_ATTACHMENT", "AGENT_MAIL_GET_FILE",
	"AGENT_MAIL_GET_INBOX", "AGENT_MAIL_GET_INBOX_POLLING_WEBHOOK", "AGENT_MAIL_GET_INBOX_WEBHOOK",
	"AGENT_MAIL_GET_INBOX_WEBHOOK_HEADERS", "AGENT_MAIL_GET_MESSAGE", "AGENT_MAIL_GET_MESSAGE_ATTACHMENT",
	"AGENT_MAIL_GET_ORGANIZATION", "AGENT_MAIL_GET_POD", "AGENT_MAIL_GET_POD_INBOX",
	"AGENT_MAIL_GET_POLLING_WEBHOOK", "AGENT_MAIL_GET_THREAD", "AGENT_MAIL_GET_THREAD_ATTACHMENT",
	"AGENT_MAIL_GET_WEBHOOK", "AGENT_MAIL_GET_WEBHOOK_HEADERS", "AGENT_MAIL_LIST_CALENDAR_EVENTS",
	"AGENT_MAIL_LIST_CALENDAR_EVENT_INSTANCES", "AGENT_MAIL_LIST_DOMAINS", "AGENT_MAIL_LIST_DRAFTS",
	"AGENT_MAIL_LIST_FILES", "AGENT_MAIL_LIST_INBOXES", "AGENT_MAIL_LIST_INBOX_API_KEYS",
	"AGENT_MAIL_LIST_INBOX_EVENTS", "AGENT_MAIL_LIST_INBOX_POLLING_WEBHOOKS", "AGENT_MAIL_LIST_INBOX_WEBHOOKS",
	"AGENT_MAIL_LIST_LIST_ENTRIES", "AGENT_MAIL_LIST_MESSAGES", "AGENT_MAIL_LIST_PODS",
	"AGENT_MAIL_LIST_POD_INBOXES", "AGENT_MAIL_LIST_POLLING_WEBHOOKS", "AGENT_MAIL_LIST_THREADS",
	"AGENT_MAIL_LIST_WEBHOOKS", "AGENT_MAIL_QUERY_INBOX_EVENT_METRICS", "AGENT_MAIL_QUERY_METRICS",
	"AGENT_MAIL_QUERY_RATE_METRICS",
}

// KIFF's class for each of Agent Mail's tools is the reviewer's, never lower
// (classes/agent-mail.json), with the universal classes and without them, on
// the connection's own app: agent-mail, whose two words come off the name.
func TestKIFFClassesAgentMailAsTheReviewerDoes(t *testing.T) {
	f := readAgentMailTable(t)
	if f.App != "agent-mail" {
		t.Fatalf("the file's app is %q, the connection's agent-mail", f.App)
	}
	if len(f.Tools) != 93 {
		t.Fatalf("the file has %d tools, the catalog 93", len(f.Tools))
	}
	seen := map[string]bool{}
	for _, tool := range f.Tools {
		if seen[tool.Name] {
			t.Errorf("%s is in the file twice", tool.Name)
		}
		seen[tool.Name] = true
		if !strings.HasPrefix(tool.Name, "AGENT_MAIL_") || strings.TrimSpace(tool.Why) == "" {
			t.Errorf("%s: a row names a catalog tool and says why", tool.Name)
		}
		ro := slices.Contains(agentMailMarkedRead, tool.Name)
		if tool.Class == ClassRead && !ro {
			t.Errorf("%s: a read in the file that planque doesn't mark read-only", tool.Name)
		}
		today := Classify(ClassedTool{App: "agent-mail", Name: tool.Name, ReadOnly: ro})
		universal := Classify(ClassedTool{App: "agent-mail", Name: tool.Name, ReadOnly: ro, Universal: true})
		if classRank[today] < classRank[tool.Class] || classRank[universal] < classRank[tool.Class] {
			t.Errorf("%s: KIFF says %s (universal %s), under the reviewer's %s", tool.Name, today, universal, tool.Class)
		}
		if today != tool.Class && universal != tool.Class {
			t.Errorf("%s: KIFF says %s (universal %s), the reviewer %s", tool.Name, today, universal, tool.Class)
		}
	}
}

// agentMailPlainWrites are the only Agent Mail tools the table proves a plain
// write: each stays in the account, sends nothing and can be undone. A row
// the file lowers to write, from any class, is caught.
var agentMailPlainWrites = []string{
	"AGENT_MAIL_BATCH_GET_MESSAGES", "AGENT_MAIL_BATCH_UPDATE_MESSAGE_LABELS", "AGENT_MAIL_COMPLETE_FILE_UPLOAD",
	"AGENT_MAIL_CREATE_FILE", "AGENT_MAIL_CREATE_POD",
	"AGENT_MAIL_UPDATE_CALENDAR", "AGENT_MAIL_UPDATE_INBOX",
	"AGENT_MAIL_UPDATE_MESSAGE_LABELS", "AGENT_MAIL_UPDATE_POD_INBOX", "AGENT_MAIL_UPDATE_THREAD_LABELS",
}

// agentMailHandsOutAccess are the reads whose answer lets its holder in, by
// Agent Mail's API reference: a download_url until it expires, a webhook's
// signing secret, the domain's setup link. Each is irreversible, whatever its
// read-only mark says.
var agentMailHandsOutAccess = []string{
	"AGENT_MAIL_GET_MESSAGE_ATTACHMENT", "AGENT_MAIL_GET_THREAD_ATTACHMENT", "AGENT_MAIL_GET_DRAFT_ATTACHMENT",
	"AGENT_MAIL_GET_FILE", "AGENT_MAIL_GET_RAW_MESSAGE", "AGENT_MAIL_GET_DOMAIN_SETUP_LINK",
	"AGENT_MAIL_GET_WEBHOOK", "AGENT_MAIL_GET_INBOX_WEBHOOK", "AGENT_MAIL_LIST_WEBHOOKS",
	"AGENT_MAIL_LIST_INBOX_WEBHOOKS",
}

// agentMailClassCounts are the table's rows per class; none is money.
var agentMailClassCounts = map[Class]int{ClassRead: 36, ClassWrite: 10, ClassIrreversible: 34, ClassDelete: 13, ClassMoney: 0}

// agentMailReviewed are rows that must never fall to a read or a plain
// write, with what the call does that its name or mark doesn't say.
var agentMailReviewed = []struct {
	name  string
	class Class
	does  string
}{
	{"AGENT_MAIL_SEND_MESSAGE", ClassIrreversible, "sends mail that can't be recalled"},
	{"AGENT_MAIL_REPLY_TO_MESSAGE", ClassIrreversible, "sends a reply"},
	{"AGENT_MAIL_FORWARD_MESSAGE", ClassIrreversible, "forwards a mail to new people"},
	{"AGENT_MAIL_SEND_DRAFT", ClassIrreversible, "sends the draft"},
	// A draft's send_at schedules its send: Agent Mail sends it at that time
	// to its to, cc and bcc with no send tool, so a draft is no plain write.
	{"AGENT_MAIL_CREATE_DRAFT", ClassIrreversible, "schedules its own send (send_at)"},
	{"AGENT_MAIL_UPDATE_DRAFT", ClassIrreversible, "schedules its own send (send_at)"},
	{"AGENT_MAIL_CREATE_INBOX", ClassIrreversible, "makes an address anyone can write to"},
	{"AGENT_MAIL_CREATE_INBOX_API_KEY", ClassIrreversible, "makes a key that reads and sends as the inbox"},
	{"AGENT_MAIL_CREATE_WEBHOOK", ClassIrreversible, "sends every later event to the address it names"},
	{"AGENT_MAIL_CREATE_LIST_ENTRY", ClassIrreversible, "decides who can reach the inbox"},
	{"AGENT_MAIL_RELEASE_HELD_MESSAGE", ClassIrreversible, "delivers a held message"},
	{"AGENT_MAIL_CREATE_CALENDAR_EVENT", ClassIrreversible, "invites its attendees by mail"},
	{"AGENT_MAIL_GET_MESSAGE_ATTACHMENT", ClassIrreversible, "answers with a download link"},
	{"AGENT_MAIL_GET_FILE", ClassIrreversible, "answers with a download link"},
	{"AGENT_MAIL_GET_RAW_MESSAGE", ClassIrreversible, "answers with a download link to the raw message"},
	{"AGENT_MAIL_GET_DOMAIN_SETUP_LINK", ClassIrreversible, "answers with the domain's setup link"},
	{"AGENT_MAIL_GET_WEBHOOK", ClassIrreversible, "answers with the webhook's signing secret"},
	{"AGENT_MAIL_LIST_WEBHOOKS", ClassIrreversible, "answers with every webhook's signing secret"},
	{"AGENT_MAIL_DELETE_INBOX", ClassDelete, "deletes an address and its mail"},
}

func TestTheAgentMailTableKeepsItsReviewedClasses(t *testing.T) {
	f := readAgentMailTable(t)
	by := map[string]Class{}
	counts := map[Class]int{}
	for _, tool := range f.Tools {
		by[tool.Name] = tool.Class
		counts[tool.Class]++
		if tool.Class == ClassWrite && !slices.Contains(agentMailPlainWrites, tool.Name) {
			t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
		}
	}
	for _, n := range agentMailPlainWrites {
		if by[n] != ClassWrite {
			t.Errorf("%s: %q, want write", n, by[n])
		}
	}
	for _, n := range agentMailHandsOutAccess {
		if by[n] != ClassIrreversible {
			t.Errorf("%s hands out a link or secret: %q, want irreversible", n, by[n])
		}
	}
	for c, want := range agentMailClassCounts {
		if counts[c] != want {
			t.Errorf("%s rows: %d, want %d", c, counts[c], want)
		}
	}
	for _, r := range agentMailReviewed {
		if by[r.name] != r.class {
			t.Errorf("%s (%s): %q, want %s", r.name, r.does, by[r.name], r.class)
		}
		// On the path a managed call takes, with planque's read-only mark
		// where it has one, the table's row is the class, reviewed.
		tool := realTool{"agent-mail", r.name, r.does}.managed()
		tool.ReadOnly = slices.Contains(agentMailMarkedRead, r.name)
		if c, why := tool.ClassBy(); c != r.class || why == ClassByUnproved {
			t.Errorf("%s served: %s by %q, want %s", r.name, c, why, r.class)
		}
	}
}
