package gateway

import "testing"

// Three more of Cal.com's webhook reads answer the same webhook object as the seven already
// held, with its signing secret whole: the event type's webhook list (read live on a test
// account, the secret came back as set), the team event type's webhook list, and an OAuth
// client's webhook by id. Whoever holds the secret signs deliveries the subscriber's endpoint
// accepts as Cal.com's own.

func TestACalEventTypeWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_WEBHOOKS_FOR_EVENT_TYPE", "answers the webhook's signing secret", map[string]any{})
}

func TestACalTeamEventTypeWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_GET_TEAM_EVENT_TYPE_WEBHOOKS", "answers the webhook's signing secret", map[string]any{})
}

func TestACalOAuthClientWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_OAUTH_CLIENT_WEBHOOK_BY_ID", "answers the webhook's signing secret", map[string]any{})
}
