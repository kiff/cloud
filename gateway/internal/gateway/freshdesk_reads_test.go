package gateway

import "testing"

// Freshdesk's automation rules answer each webhook action's api_key and
// auth_header (username and password), as Freshdesk's API reference shows
// for both the list and the view: whoever holds them calls the system the
// webhook points to, so each read hands out a credential and asks every
// call. The list starts with a read verb, so its row raises it.
var freshdeskCredentialReads = []string{"FRESHDESK_LIST_AUTOMATION_RULES", "FRESHDESK_VIEW_AUTOMATIONS"}

// A canned response answers its attachments' attachment_url, the same file
// link as a ticket's, and a folder's responses answer each one's: each hands
// out a link and asks every call.
var freshdeskLinkReads = []string{"FRESHDESK_VIEW_A_CANNED_RESPONSE", "FRESHDESK_GET_FOLDER_RESPONSES"}

// The other VIEW_ reads answer no key, password or file link. Their names
// have no verb a rule knows, so without a row each is held as unknown and
// asked on every call; held by review, a Card's count answers it.
var freshdeskHeldReads = []string{
	"FRESHDESK_CURRENTLY_AUTHENTICATED_AGENT", "FRESHDESK_VIEW_GROUP", "FRESHDESK_VIEW_SKILL",
	"FRESHDESK_VIEW_NOTIFICATIONS", "FRESHDESK_VIEW_EMAIL", "FRESHDESK_VIEW_EMAIL_CONFIGS",
	"FRESHDESK_VIEW_BUSINESS_HOUR", "FRESHDESK_VIEW_COMPANY_FIELD", "FRESHDESK_VIEW_CONTACT_FIELD",
	"FRESHDESK_VIEW_TICKET_FIELD", "FRESHDESK_VIEW_TICKET_FORM_FIELD", "FRESHDESK_VIEW_PRODUCTS",
	"FRESHDESK_VIEW_SETTINGS", "FRESHDESK_VIEW_SOLUTIONS", "FRESHDESK_VIEW_SOLUTION_CATEGORY",
	"FRESHDESK_VIEW_SOLUTION_FOLDER",
}

func freshdeskTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "freshdesk", ReadOnly: readOnly, Universal: true}
}

func TestEachFreshdeskReadThatHandsOutAsksEveryCall(t *testing.T) {
	for _, n := range append(append([]string{}, freshdeskCredentialReads...), freshdeskLinkReads...) {
		for _, ro := range []bool{true, false} {
			tool := freshdeskTool(n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
	}
	for _, n := range freshdeskCredentialReads {
		if tt, ok := tableEntry("freshdesk", n); !ok || tt.handsOut != HandsOutCredential {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutCredential)
		}
	}
	for _, n := range freshdeskLinkReads {
		if tt, ok := tableEntry("freshdesk", n); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutLink)
		}
	}
}

func TestEachHeldFreshdeskReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(freshdeskHeldReads) != 16 {
		t.Fatalf("%d held reads, want 16", len(freshdeskHeldReads))
	}
	for _, n := range freshdeskHeldReads {
		tool := freshdeskTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := freshdeskTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
