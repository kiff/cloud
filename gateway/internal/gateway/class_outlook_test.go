package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

type outlookTable struct {
	Tools []struct {
		Name  string `json:"name"`
		Class Class  `json:"class"`
		Why   string `json:"why"`
	} `json:"tools"`
}

func readOutlookTable(t *testing.T) outlookTable {
	t.Helper()
	raw, err := os.ReadFile("classes/outlook.json")
	if err != nil {
		t.Fatal(err)
	}
	var f outlookTable
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// KIFF's class for each of Outlook's tools is the reviewer's, never lower
// (classes/outlook.json), with the universal classes and without them. A row
// equals KIFF's class on one of the two: a read marked query_ is a read only
// on the universal classes, and a name the universal rule doesn't know is
// irreversible there as unknown. planque's read_only stands in for the
// vendor's hint: true only for the file's reads.
func TestKIFFClassesOutlookAsTheReviewerDoes(t *testing.T) {
	f := readOutlookTable(t)
	if len(f.Tools) != 317 {
		t.Fatalf("the file has %d tools, the catalog 317", len(f.Tools))
	}
	seen := map[string]bool{}
	for _, tool := range f.Tools {
		if seen[tool.Name] {
			t.Errorf("%s is in the file twice", tool.Name)
		}
		seen[tool.Name] = true
		if !strings.HasPrefix(tool.Name, "OUTLOOK_") || strings.TrimSpace(tool.Why) == "" {
			t.Errorf("%s: a row names a catalog tool and says why", tool.Name)
		}
		ro := tool.Class == ClassRead
		today := Classify(ClassedTool{App: "outlook", Name: tool.Name, ReadOnly: ro})
		universal := Classify(ClassedTool{App: "outlook", Name: tool.Name, ReadOnly: ro, Universal: true})
		if classRank[today] < classRank[tool.Class] || classRank[universal] < classRank[tool.Class] {
			t.Errorf("%s: KIFF says %s (universal %s), under the reviewer's %s", tool.Name, today, universal, tool.Class)
		}
		if today != tool.Class && universal != tool.Class {
			t.Errorf("%s: KIFF says %s (universal %s), the reviewer %s", tool.Name, today, universal, tool.Class)
		}
	}
}

// outlookPlainWrites are the only Outlook tools the table proves a plain
// write: each stays in the mailbox, sends nothing and can be undone (drafts,
// attachments on a draft or event, folders, contacts, categories, tasks,
// single moves). A row the file lowers to write, from any class, is caught.
var outlookPlainWrites = []string{
	"OUTLOOK_ADD_EVENT_ATTACHMENT", "OUTLOOK_ADD_MAIL_ATTACHMENT", "OUTLOOK_COPY_MAIL_FOLDER", "OUTLOOK_COPY_MESSAGE",
	"OUTLOOK_COPY_MESSAGE_FROM_CHILD_FOLDER", "OUTLOOK_COPY_MESSAGE_FROM_MAIL_FOLDER", "OUTLOOK_COPY_ME_MAIL_FOLDER",
	"OUTLOOK_CREATE_ATTACHMENT_UPLOAD_SESSION", "OUTLOOK_CREATE_ATTACHMENT_UPLOAD_SESSION_IN_CHILD_FOLDER",
	"OUTLOOK_CREATE_CALENDAR", "OUTLOOK_CREATE_CALENDAR_EVENT_ATTACHMENT",
	"OUTLOOK_CREATE_CALENDAR_EVENT_ATTACHMENT_UPLOAD_SESSION", "OUTLOOK_CREATE_CALENDAR_GROUP",
	"OUTLOOK_CREATE_CALENDAR_GROUP_CALENDAR_EVENT_ATTACHMENT", "OUTLOOK_CREATE_CALENDAR_GROUP_CALENDAR_EVENT_EXTENSION",
	"OUTLOOK_CREATE_CAL_GROUP_EVENT_ATTACH_UPLOAD", "OUTLOOK_CREATE_CONTACT", "OUTLOOK_CREATE_CONTACT_FOLDER",
	"OUTLOOK_CREATE_CONTACT_FOLDER_CHILD_FOLDER", "OUTLOOK_CREATE_DRAFT", "OUTLOOK_CREATE_DRAFT_REPLY",
	"OUTLOOK_CREATE_EVENT_ATTACHMENT", "OUTLOOK_CREATE_EVENT_ATTACHMENT_UPLOAD_SESSION", "OUTLOOK_CREATE_MAIL_FOLDER",
	"OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE", "OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE_ATTACHMENT",
	"OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE_ATTACHMENT_UPLOAD_SESSION", "OUTLOOK_CREATE_MESSAGE_ATTACHMENT",
	"OUTLOOK_CREATE_ME_CALENDAR_EVENT_EXTENSION", "OUTLOOK_CREATE_ME_CHILD_FOLDER_MESSAGE",
	"OUTLOOK_CREATE_ME_CONTACT_FOLDERS_CONTACTS", "OUTLOOK_CREATE_ME_CONTACT_FOLDERS_CONTACTS_EXTENSIONS",
	"OUTLOOK_CREATE_ME_CONTACT_FOLDERS_EXTENSIONS", "OUTLOOK_CREATE_ME_CONTACT_IN_CHILD_FOLDER",
	"OUTLOOK_CREATE_ME_EVENT_ATTACHMENT_UPLOAD_SESSION", "OUTLOOK_CREATE_ME_INFERENCE_CLASSIFICATION_OVERRIDE",
	"OUTLOOK_CREATE_ME_MESSAGE_REPLY_ALL_DRAFT", "OUTLOOK_CREATE_ME_REPLY_ALL_DRAFT", "OUTLOOK_CREATE_REPLY_ALL_DRAFT",
	"OUTLOOK_CREATE_TASK", "OUTLOOK_CREATE_USER_CALENDAR_EVENT_ATTACHMENT",
	"OUTLOOK_CREATE_USER_CALENDAR_GROUP_CALENDAR", "OUTLOOK_CREATE_USER_CONTACTS_EXTENSIONS",
	"OUTLOOK_CREATE_USER_MAIL_CHILD_FOLDER_MSG_EXT", "OUTLOOK_CREATE_USER_MAIL_FOLDERS_CHILD_FOLDERS",
	"OUTLOOK_CREATE_USER_MAIL_FOLDER_MESSAGE_EXTENSION", "OUTLOOK_CREATE_USER_MAIL_FOLDER_MESSAGE_REPLY_DRAFT",
	"OUTLOOK_CREATE_USER_MASTER_CATEGORY", "OUTLOOK_CREATE_USER_MESSAGE", "OUTLOOK_CREATE_USER_MESSAGE_ATTACHMENT",
	"OUTLOOK_DOWNLOAD_GROUP_POST_ATTACHMENT", "OUTLOOK_DOWNLOAD_OUTLOOK_ATTACHMENT", "OUTLOOK_DOWNLOAD_PROFILE_PHOTO",
	"OUTLOOK_MOVE_MAIL_FOLDER", "OUTLOOK_MOVE_MESSAGE", "OUTLOOK_MOVE_MESSAGE_FROM_CHILD_FOLDER",
	"OUTLOOK_MOVE_MESSAGE_FROM_FOLDER", "OUTLOOK_MOVE_ME_MAIL_FOLDER", "OUTLOOK_TRANSLATE_EXCHANGE_IDS",
	"OUTLOOK_UPDATE_CALENDAR_GROUP", "OUTLOOK_UPDATE_CALENDAR_GROUPS_CALENDARS", "OUTLOOK_UPDATE_CHILD_FOLDER_CONTACT",
	"OUTLOOK_UPDATE_CONTACT", "OUTLOOK_UPDATE_CONTACT_FOLDER", "OUTLOOK_UPDATE_CONTACT_FOLDERS_CONTACTS",
	"OUTLOOK_UPDATE_CONTACT_FOLDER_CHILD_FOLDER", "OUTLOOK_UPDATE_EMAIL", "OUTLOOK_UPDATE_EVENT_EXTENSION",
	"OUTLOOK_UPDATE_EVENT_EXTENSION_IN_CALENDAR_GROUP", "OUTLOOK_UPDATE_INFERENCE_CLASSIFICATION",
	"OUTLOOK_UPDATE_MAIL_FOLDER", "OUTLOOK_UPDATE_MASTER_CATEGORY", "OUTLOOK_UPDATE_ME_CONTACTS_EXTENSIONS",
	"OUTLOOK_UPDATE_TODO_CHECKLIST_ITEM", "OUTLOOK_UPDATE_TODO_TASK", "OUTLOOK_UPDATE_USER_CALENDAR",
	"OUTLOOK_UPDATE_USER_CALENDARS", "OUTLOOK_UPDATE_USER_CHILD_FOLDER_MESSAGE",
	"OUTLOOK_UPDATE_USER_CONTACTS_EXTENSIONS", "OUTLOOK_UPDATE_USER_CONTACTS_EXTENSIONS_DIRECT",
	"OUTLOOK_UPDATE_USER_CONTACT_EXTENSION", "OUTLOOK_UPDATE_USER_EVENTS_EXTENSIONS",
	"OUTLOOK_UPDATE_USER_INFERENCE_CLASSIFICATION_OVERRIDE", "OUTLOOK_UPDATE_USER_MAIL_FOLDERS_CHILD_FOLDERS",
	"OUTLOOK_UPDATE_USER_MAIL_FOLDER_MESSAGE", "OUTLOOK_UPDATE_USER_MAIL_FOLDER_MESSAGE_EXTENSION",
	"OUTLOOK_UPDATE_USER_MESSAGE_EXTENSION", "OUTLOOK_WHO_AM_I",
}

// outlookClassCounts are the table's rows per class; none is money.
var outlookClassCounts = map[Class]int{ClassRead: 130, ClassWrite: 88, ClassIrreversible: 47, ClassDelete: 52, ClassMoney: 0}

// outlookReviewed are rows that must never fall to a plain write, with what
// the call does that its name doesn't say.
var outlookReviewed = []struct {
	name  string
	class Class
	does  string
}{
	{"OUTLOOK_SEND_EMAIL", ClassIrreversible, "sends mail that can't be recalled"},
	{"OUTLOOK_REPLY_EMAIL", ClassIrreversible, "sends a reply"},
	{"OUTLOOK_FORWARD_MESSAGE", ClassIrreversible, "forwards a mail to new people"},
	{"OUTLOOK_CREATE_EMAIL_RULE", ClassIrreversible, "a rule can forward every later mail"},
	{"OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE_RULE", ClassIrreversible, "a rule can forward or redirect every later mail"},
	{"OUTLOOK_UPDATE_MAILBOX_SETTINGS", ClassIrreversible, "an automatic reply answers everyone who writes"},
	{"OUTLOOK_CREATE_CALENDAR_PERMISSION", ClassIrreversible, "shares a calendar with a person"},
	{"OUTLOOK_CALENDAR_CREATE_EVENT", ClassIrreversible, "invites its attendees by mail"},
	{"OUTLOOK_UPDATE_CALENDAR_EVENT", ClassIrreversible, "mails every attendee the change"},
	{"OUTLOOK_ACCEPT_EVENT", ClassIrreversible, "answers the organizer"},
	{"OUTLOOK_BATCH_MOVE_MESSAGES", ClassIrreversible, "moves many messages out of where people look"},
	{"OUTLOOK_PIN_MESSAGE", ClassIrreversible, "pins a message every chat member sees"},
	{"OUTLOOK_PERMANENT_DELETE_MESSAGE", ClassDelete, "deletes past Deleted Items"},
}

func TestTheOutlookTableKeepsItsReviewedClasses(t *testing.T) {
	f := readOutlookTable(t)
	by := map[string]Class{}
	counts := map[Class]int{}
	for _, tool := range f.Tools {
		by[tool.Name] = tool.Class
		counts[tool.Class]++
		if tool.Class == ClassWrite && !slices.Contains(outlookPlainWrites, tool.Name) {
			t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
		}
	}
	for _, n := range outlookPlainWrites {
		if by[n] != ClassWrite {
			t.Errorf("%s: %q, want write", n, by[n])
		}
	}
	for c, want := range outlookClassCounts {
		if counts[c] != want {
			t.Errorf("%s rows: %d, want %d", c, counts[c], want)
		}
	}
	for _, r := range outlookReviewed {
		if by[r.name] != r.class {
			t.Errorf("%s (%s): %q, want %s", r.name, r.does, by[r.name], r.class)
		}
		// On the path a managed call takes, the table's row is the class,
		// reviewed, and never the unproved write's.
		tool := realTool{"outlook", r.name, r.does}.managed()
		if c, why := tool.ClassBy(); c != r.class || why == ClassByUnproved {
			t.Errorf("%s served: %s by %q, want %s", r.name, c, why, r.class)
		}
	}
}
