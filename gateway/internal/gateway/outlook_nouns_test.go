package gateway

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

func outlookTool(name string, readOnly bool) Tool {
	return Tool{Name: strings.ToLower(name), VendorTool: name, App: "outlook", ReadOnly: readOnly, Universal: true}
}

// Outlook's reviewed noun row: "user" in a read planque marks read-only is
// the path segment a mailbox's own calendars, events, messages and
// attachments hang from (GET /users/{id}/calendar/events). Every served
// Outlook read that a "user" alone raised, and that answers the mailbox, is
// a read.
func TestOutlooksReadsOfAMailboxAreReads(t *testing.T) {
	for _, name := range []string{
		"OUTLOOK_GET_USER_CALENDAR",
		"OUTLOOK_GET_USER_CALENDAR_EVENT",
		"OUTLOOK_GET_USER_CALENDAR_GROUP_EVENT",
		"OUTLOOK_GET_USER_CALENDAR_GROUP_EVENT_ATTACHMENT",
		"OUTLOOK_GET_USER_CHILD_FOLDER_MESSAGE",
		"OUTLOOK_GET_USER_EVENT_EXTENSION",
		"OUTLOOK_GET_USER_MESSAGES_ATTACHMENTS",
		"OUTLOOK_LIST_USER_CALENDARS_EVENTS",
		"OUTLOOK_LIST_USER_CALENDAR_EVENTS_ATTACHMENTS",
		"OUTLOOK_LIST_USER_CALENDAR_EVENT_INSTANCES",
		"OUTLOOK_LIST_USER_CALENDAR_GROUPS_CALENDAR_VIEW",
		"OUTLOOK_LIST_USER_CALENDAR_GROUP_EVENT_INSTANCES",
		"OUTLOOK_LIST_USER_CALENDAR_VIEW",
	} {
		if c := outlookTool(name, true).Class(); c != ClassRead {
			t.Errorf("%s: %s, want read", name, c)
		}
	}
}

// A read that answers people (the organization's directory, a person found
// by address, a person's contacts) keeps its raise through its own reviewed
// held row, and a read of who may open a calendar or which roles it may be
// shared with keeps it through its words. A write of a user's calendar or
// mail stays what its verb says: the row covers reads only.
func TestOutlooksReadsOfPeopleStayRaised(t *testing.T) {
	for _, name := range []string{
		"OUTLOOK_GET_USER_BY_EMAIL",
		"OUTLOOK_LIST_USERS",
		"OUTLOOK_LIST_USER_CONTACTS",
		"OUTLOOK_LIST_USER_CALENDARS_CALENDAR_PERMISSIONS",
		"OUTLOOK_GET_USER_CALENDAR_GROUP_CALENDAR_PERMISSION",
		"OUTLOOK_GET_USER_CALENDAR_ALLOWED_SHARING_ROLES",
		"OUTLOOK_LIST_DIRECT_GROUP_MEMBERSHIPS",
	} {
		if c := outlookTool(name, true).Class(); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
	for _, name := range []string{"OUTLOOK_CREATE_USER_CALENDAR_EVENT", "OUTLOOK_UPDATE_USER_CALENDAR_EVENT", "OUTLOOK_DELETE_USER_CALENDAR_EVENT"} {
		if c := outlookTool(name, false).Class(); c == ClassRead {
			t.Errorf("%s: read; a write of a user's calendar is no read", name)
		}
	}
}

// Outlook's table holds its one noun row: user on reads, with Microsoft's
// own reference.
func TestOutlookTableNamesUser(t *testing.T) {
	raw, err := fs.ReadFile(classFiles, "classes/outlook.json")
	if err != nil {
		t.Fatal(err)
	}
	var tb struct {
		Nouns []map[string]string `json:"nouns"`
	}
	if err := json.Unmarshal(raw, &tb); err != nil {
		t.Fatal(err)
	}
	on := map[string]string{}
	for _, n := range tb.Nouns {
		on[n["noun"]] = n["on"]
		if !strings.HasPrefix(n["reference"], "https://learn.microsoft.com/en-us/graph/") {
			t.Errorf("noun %q: reference %q isn't Microsoft's own", n["noun"], n["reference"])
		}
	}
	if len(on) != 1 || on["user"] != "reads" {
		t.Errorf("outlook's nouns: %v, want user on reads", on)
	}
}

// Every read that answers people, or a person's address book, is an access
// read on every app, so each has its own held row: a contact, a list or a
// change feed of contacts, the folders of a person's address book (a list of
// them can expand each folder's contacts), a contact's extensions and photo
// details, a search of the people the signed-in person works with, and other
// people's free/busy.
func TestOutlooksReadsOfContactsAndPeopleAreHeld(t *testing.T) {
	for _, name := range outlookPeopleReads {
		if c := outlookTool(name, true).Class(); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
		row, ok := tableRow("outlook", name)
		if !ok || row.Does != "held" || !strings.HasPrefix(row.Why, "Held: answers ") {
			t.Errorf("%s: no reviewed held row (%+v)", name, row)
		}
	}
}

var outlookPeopleReads = []string{
	"OUTLOOK_GET_ME_CONTACTS",
	"OUTLOOK_GET_CONTACT_FROM_FOLDER",
	"OUTLOOK_GET_ME_CONTACT_FROM_CHILD_FOLDER",
	"OUTLOOK_LIST_CHILD_FOLDER_CONTACTS",
	"OUTLOOK_LIST_CONTACTS_DELTA",
	"OUTLOOK_GET_CONTACT_FOLDER",
	"OUTLOOK_GET_CONTACT_FOLDERS",
	"OUTLOOK_GET_ME_CONTACT_FOLDERS_CHILD_FOLDER",
	"OUTLOOK_LIST_CONTACT_FOLDER_CHILD_FOLDERS",
	"OUTLOOK_LIST_CONTACT_FOLDERS_DELTA",
	"OUTLOOK_GET_CONTACT_EXTENSION",
	"OUTLOOK_GET_ME_CONTACTS_EXTENSIONS",
	"OUTLOOK_GET_CONTACT_PHOTO_METADATA",
	"OUTLOOK_SEARCH_PEOPLE",
	"OUTLOOK_GET_CALENDAR_GROUP_SCHEDULE",
	"OUTLOOK_GET_CALENDAR_SCHEDULE",
	"OUTLOOK_GET_SCHEDULE",
}

type outlookRow struct {
	Name  string `json:"name"`
	Class string `json:"class"`
	Does  string `json:"does"`
	Why   string `json:"why"`
}

// tableRow is app's reviewed row for the tool, as its table file holds it.
func tableRow(app, name string) (outlookRow, bool) {
	raw, err := fs.ReadFile(classFiles, "classes/"+app+".json")
	if err != nil {
		return outlookRow{}, false
	}
	var tb struct {
		Tools []outlookRow `json:"tools"`
	}
	if json.Unmarshal(raw, &tb) != nil {
		return outlookRow{}, false
	}
	for _, r := range tb.Tools {
		if r.Name == name {
			return r, true
		}
	}
	return outlookRow{}, false
}
