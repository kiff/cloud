package gateway

import "testing"

// MailerLite's webhook reads answer each webhook with its "secret" (the API
// reference's list and get responses show it in full). MailerLite signs every
// delivery with it, so whoever holds it can send the account's receiver an
// event that reads as MailerLite's own. Agent Mail's and Cal.com's webhook
// reads hand out a credential and ask every call for the same reason; these
// two run with no ask.
func TestAMailerLiteWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailerlite", "MAILERLITE_GET_WEBHOOKS", "answers each webhook's signing secret", map[string]any{"limit": 50})
}

func TestAMailerLiteWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailerlite", "MAILERLITE_GET_WEBHOOK", "answers the webhook's signing secret", map[string]any{"webhook_id": "68079566047937883"})
}
