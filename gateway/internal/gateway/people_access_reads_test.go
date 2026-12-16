package gateway

import (
	"strings"
	"testing"
)

// A read of who can see or get into something, of who was invited, or of a
// person's own address book or a directory of people, is held on every app:
// each has its own reviewed held row, so a noun row or a later rule can't
// lower it unseen. The people a business's own record is about (a CRM's
// contacts, a booking's attendees, a deal's participants and followers) stay
// reads, and what leaves with them is held where it leaves.
func TestReadsOfAccessAndAddressBooksAreHeldOnEveryApp(t *testing.T) {
	for _, tc := range peopleAccessReads {
		tool := Tool{Name: strings.ToLower(tc.name), VendorTool: tc.name, App: tc.app, ReadOnly: true, Universal: true}
		if c := tool.Class(); c != ClassIrreversible {
			t.Errorf("%s/%s: %s, want irreversible", tc.app, tc.name, c)
		}
		row, ok := tableRow(tc.app, tc.name)
		if !ok || row.Does != "held" || row.Class != "irreversible" || !strings.HasPrefix(row.Why, "Held: answers ") {
			t.Errorf("%s/%s: no reviewed held row (%+v)", tc.app, tc.name, row)
		}
	}
}

// The people a business's own record is about stay reads (the line, ruled):
// a booking's attendees, a deal's followers and participants, a chat
// channel's followers, a ticket's followers, a meeting's participants, and a
// CRM's contacts and persons.
func TestThePeopleARecordIsAboutStayReads(t *testing.T) {
	for _, tc := range []struct{ app, name string }{
		{"cal", "CAL_LIST_ATTENDEES"},
		{"clickup", "CLICKUP_GET_CHAT_CHANNEL_FOLLOWERS"},
		{"zendesk", "ZENDESK_GET_TICKET_FOLLOWERS"},
		{"pipedrive", "PIPEDRIVE_LIST_DEAL_FOLLOWERS"},
		{"pipedrive", "PIPEDRIVE_LIST_PARTICIPANTS_OF_A_DEAL"},
		{"pipedrive", "PIPEDRIVE_GET_PERSON"},
		{"hubspot", "HUBSPOT_READ_CONTACT"},
		{"hubspot", "HUBSPOT_LIST_CONTACTS"},
	} {
		tool := Tool{Name: strings.ToLower(tc.name), VendorTool: tc.name, App: tc.app, ReadOnly: true, Universal: true}
		if c := tool.Class(); c != ClassRead {
			t.Errorf("%s/%s: %s, want read", tc.app, tc.name, c)
		}
	}
}

var peopleAccessReads = []struct{ app, name string }{
	// who can see or get in, and with what role
	{"asana", "ASANA_GET_ACCESS_REQUESTS"},
	{"clickup", "CLICKUP_GET_GUEST"},
	{"zendesk", "ZENDESK_GET_TICKET_COLLABORATORS"},
	{"zendesk", "ZENDESK_LIST_ZENDESK_ACCESS_RULES"},
	{"zendesk", "ZENDESK_SHOW_ACCESS_RULE"},
	{"supabase", "SUPABASE_GET_JIT_ACCESS"},
	{"supabase", "SUPABASE_GET_JIT_ACCESS_CONFIG"},
	{"supabase", "SUPABASE_LIST_JIT_ACCESS"},
	{"googlebigquery", "GOOGLEBIGQUERY_LIST_ROW_ACCESS_POLICIES"},
	{"zoho", "ZOHO_LIST_ACCESS_SETTINGS"},
	{"googledrive", "GOOGLEDRIVE_LIST_ACCESS_PROPOSALS"},
	{"googlesuper", "GOOGLESUPER_LIST_ACCESS_PROPOSALS"},
	{"googlesuper", "GOOGLESUPER_LIST_ACCESS_BINDINGS"},
	{"microsoft-teams", "MICROSOFT_TEAMS_LIST_GROUP_OWNERS"},
	{"microsoft-teams", "MICROSOFT_TEAMS_LIST_APPLICATION_OWNERS"},
	{"outlook", "OUTLOOK_GET_CALENDAR_PERMISSION"},
	{"outlook", "OUTLOOK_GET_CALENDAR_PERMISSION_FROM_CALENDAR"},
	{"outlook", "OUTLOOK_GET_USER_CALENDAR_ALLOWED_SHARING_ROLES"},
	{"outlook", "OUTLOOK_GET_USER_CALENDAR_GROUP_CALENDAR_PERMISSION"},
	{"outlook", "OUTLOOK_LIST_CALENDAR_PERMISSIONS"},
	{"outlook", "OUTLOOK_LIST_EVENT_CALENDAR_CALENDAR_PERMISSIONS"},
	{"outlook", "OUTLOOK_LIST_ME_CALENDAR_PERMISSIONS"},
	{"outlook", "OUTLOOK_LIST_PRIMARY_CALENDAR_PERMISSIONS"},
	{"outlook", "OUTLOOK_LIST_USER_CALENDARS_CALENDAR_PERMISSIONS"},
	{"calendly", "CALENDLY_GET_GROUP_RELATIONSHIP"},
	{"calendly", "CALENDLY_LIST_GROUP_RELATIONSHIPS"},
	{"slack", "SLACK_LIST_ADMIN_APPS_APPROVED"},
	{"slack", "SLACK_LIST_ADMIN_APPS_REQUESTS"},
	{"slack", "SLACK_LIST_IDP_GROUPS_LINKED_TO_CHANNEL"},
	{"zendesk", "ZENDESK_GET_ZENDESK_SHARING_AGREEMENTS"},
	{"dropbox", "DROPBOX_LIST_SHARING_ALLOWLIST"},
	{"github", "GITHUB_LIST_APPS_WITH_ACCESS_TO_THE_PROTECTED_BRANCH"},
	{"microsoft-teams", "MICROSOFT_TEAMS_LIST_SERVICE_PRINCIPALS"},
	// who was invited
	{"calendly", "CALENDLY_GET_ORGANIZATION_INVITATION"},
	{"calendly", "CALENDLY_LIST_ORGANIZATION_INVITATIONS"},
	{"wrike", "WRIKE_QUERY_INVITATIONS"},
	// a person's own address book, or a directory of people
	{"microsoft-teams", "MICROSOFT_TEAMS_LIST_PEOPLE"},
	{"gmail", "GMAIL_GET_CONTACTS"},
	{"gmail", "GMAIL_GET_PEOPLE"},
	{"gmail", "GMAIL_SEARCH_PEOPLE"},
	{"googlesuper", "GOOGLESUPER_GET_CONTACTS"},
	{"googlesuper", "GOOGLESUPER_GET_PEOPLE"},
	{"googlesuper", "GOOGLESUPER_SEARCH_PEOPLE"},
}
