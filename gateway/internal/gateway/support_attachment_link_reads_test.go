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

// Each row holds its read: asked every call, and the person may not say it
// only reads.
func TestASupportAttachmentLinkReadAsksEveryCall(t *testing.T) {
	for _, rt := range []realTool{
		{"freshdesk", "FRESHDESK_VIEW_TICKET", ""}, {"freshdesk", "FRESHDESK_LIST_ALL_TICKET_CONVERSATIONS", ""},
		{"intercom", "INTERCOM_GET_CONVERSATION", ""}, {"intercom", "INTERCOM_LIST_CONVERSATIONS", ""}, {"intercom", "INTERCOM_SEARCH_CONVERSATIONS", ""},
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
