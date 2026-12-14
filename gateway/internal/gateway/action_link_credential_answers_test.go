package gateway

import "testing"

// Calendly's invitee reads answer each invitee's cancel_url and reschedule_url: public links
// that cancel or move the booking for whoever opens them, with no sign-in. Like Discord's
// invite reads, whose codes KIFF's rows hold as links that ask every call.

func TestACalendlyInviteeReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "calendly", "CALENDLY_GET_EVENT_INVITEE", "answers the invitee's cancel and reschedule links", map[string]any{})
}

func TestACalendlyInviteeListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "calendly", "CALENDLY_LIST_EVENT_INVITEES", "answers each invitee's cancel and reschedule links", map[string]any{})
}

// GitHub's manifest conversion (POST /app-manifests/{code}/conversions) answers the new app's
// client_secret, webhook_secret and pem, its private key: whoever holds them acts as the app.

func TestAGitHubAppFromManifestAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_CREATE_A_GITHUB_APP_FROM_A_MANIFEST", "answers the app's client secret, webhook secret and private key", map[string]any{})
}
