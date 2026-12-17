package gateway

import "testing"

// Freshdesk answers a ticket's attachments, and each conversation's, with
// their attachment_url: a link that opens the file for whoever holds it, with
// no Freshdesk sign-in, as Zendesk's content_url does.
func TestAFreshdeskTicketOrConversationReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "freshdesk", "FRESHDESK_VIEW_TICKET", "FRESHDESK_LIST_ALL_TICKET_CONVERSATIONS")
}

// Intercom answers a conversation's parts, and each listed or found
// conversation's source, with their attachments' url, a
// signed link that opens the file with no sign-in for 30 minutes (chat) to
// about six months (email).
func TestAnIntercomConversationReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "intercom", "INTERCOM_GET_CONVERSATION", "INTERCOM_LIST_CONVERSATIONS", "INTERCOM_SEARCH_CONVERSATIONS")
}

// Intercom answers a ticket with its ticket_attributes, whose file values
// carry a url Intercom calls "a temporary URL and will expire after 30
// minutes", and its ticket_parts, whose attachments are a conversation's.
// Search answers the same ticket objects. Each hands out a link and asks
// every call, from its reviewed row.
func TestAnIntercomTicketReadHandsOutALinkEveryCall(t *testing.T) {
	names := []string{"INTERCOM_GET_TICKET", "INTERCOM_SEARCH_TICKETS"}
	linkAnsweringReadIsReviewed(t, "intercom", names...)
	for _, n := range names {
		tool := Tool{Name: n, VendorTool: n, App: "intercom", ReadOnly: true, Universal: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutEvery {
			t.Errorf("%s: hands out on %q calls, want %q", n, got, HandsOutEvery)
		}
		if tt, ok := tableEntry("intercom", n); !ok || tt.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutLink)
		}
	}
}

// Each row holds its read: asked every call, and the person may not say it
// only reads.
func TestASupportAttachmentLinkReadAsksEveryCall(t *testing.T) {
	for _, rt := range []realTool{
		{"freshdesk", "FRESHDESK_VIEW_TICKET", ""}, {"freshdesk", "FRESHDESK_LIST_ALL_TICKET_CONVERSATIONS", ""},
		{"intercom", "INTERCOM_GET_CONVERSATION", ""}, {"intercom", "INTERCOM_LIST_CONVERSATIONS", ""}, {"intercom", "INTERCOM_SEARCH_CONVERSATIONS", ""},
		{"intercom", "INTERCOM_GET_TICKET", ""}, {"intercom", "INTERCOM_SEARCH_TICKETS", ""},
	} {
		tool := rt.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		c, by := tool.ClassBy()
		if !asksEveryCall(p) || tool.PersonMaySayRead(c, by) {
			t.Errorf("%s: not held by its hands_out row", rt.name)
		}
	}
}
