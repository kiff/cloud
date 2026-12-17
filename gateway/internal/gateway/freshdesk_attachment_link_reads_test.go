package gateway

import "testing"

// Freshdesk answers a ticket's attachments, and each conversation's, with
// their attachment_url: a link that opens the file for whoever holds it, with
// no Freshdesk sign-in, as Zendesk's content_url does.
func TestAFreshdeskTicketOrConversationReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "freshdesk", "FRESHDESK_VIEW_TICKET", "FRESHDESK_LIST_ALL_TICKET_CONVERSATIONS")
}

// Each row holds its read: asked every call, and the person may not say it
// only reads.
func TestAFreshdeskAttachmentLinkReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"FRESHDESK_VIEW_TICKET", "FRESHDESK_LIST_ALL_TICKET_CONVERSATIONS"} {
		tool := realTool{"freshdesk", name, ""}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		c, by := tool.ClassBy()
		if !asksEveryCall(p) || tool.PersonMaySayRead(c, by) {
			t.Errorf("%s: not held by its hands_out row", name)
		}
	}
}
