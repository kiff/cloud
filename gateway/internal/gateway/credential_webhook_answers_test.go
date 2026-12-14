package gateway

import "testing"

// Cal.com's webhook reads answer each webhook's signing secret ("secret", listed in the
// v2 reference's webhook output with no redaction, while customHeaders values are said to be
// always redacted). Cal.com signs every delivery with it, so whoever holds it can send the
// subscriber a booking event that reads as Cal.com's own: the twin of Discord's webhook
// reads, whose token KIFF's rows hold as a credential that asks every call.

func TestACalWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_GET_WEBHOOK_BY_ID", "answers the webhook's signing secret", map[string]any{})
}

func TestACalWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_WEBHOOKS_LIST", "answers the webhook's signing secret", map[string]any{})
}

func TestACalEventTypeWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_FETCH_WEBHOOK_BY_EVENT_TYPE_ID", "answers the webhook's signing secret", map[string]any{})
}

func TestACalTeamEventTypeWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_GET_TEAM_EVENT_TYPE_WEBHOOK", "answers the webhook's signing secret", map[string]any{})
}

func TestACalOrganizationWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_ORGANIZATION_WEBHOOKS_BY_ORG_ID", "answers the webhook's signing secret", map[string]any{})
}

func TestACalOrganizationWebhookReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_ORGANIZATION_WEBHOOK_BY_ID", "answers the webhook's signing secret", map[string]any{})
}

func TestACalOAuthClientWebhookListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_RETRIEVE_WEBHOOK_DETAILS_FOR_OAUTH_CLIENT", "answers the webhook's signing secret", map[string]any{})
}

// Zoho CRM's variables answer each variable's value, unmasked, and Zoho's reference says
// variables "can also serve as reusable authentication parameters in APIs": a read that can
// answer a credential.
func TestAZohoCRMVariablesListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoho", "ZOHO_LIST_VARIABLES", "answers variables that can hold authentication parameters", map[string]any{})
}
