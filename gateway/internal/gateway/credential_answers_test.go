package gateway

import "testing"

// Cases batch 63: reads that answer a live credential. KIFF's rule for these
// is the credential row (hands_out "credential"): whoever holds what the call
// returns can act in the account with no sign-in until it's revoked, so each
// call asks, as Supabase's API key read (reveal) and GitHub's runner
// registration token do. Each tool below answers one and runs on a Card's
// count, or as a plain read.

// GitHub's secret scanning alerts answer each detected secret's literal
// ("secret") unless the call sets hide_secret: a token or key leaked into the
// repository, and validity "active" picks the ones still live.
func TestARepoSecretScanningAlertListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_LIST_SECRET_SCANNING_ALERTS_FOR_A_REPOSITORY", "answers each leaked secret's literal", map[string]any{"owner": "o", "repo": "r"})
}

func TestASecretScanningAlertReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_SECRET_SCANNING_GET_ALERT", "answers the leaked secret's literal", map[string]any{"owner": "o", "repo": "r", "alert_number": 1})
}

func TestAnOrgSecretScanningAlertListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_SECRET_SCANNING_LIST_ALERTS_FOR_ORG", "answers each leaked secret's literal, org-wide", map[string]any{"org": "o"})
}

// Cal.com Platform's token refreshes answer a managed user's new access token
// (60 minutes) and refresh token (a year).
func TestACalTokenRefreshAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_REFRESH_OAUTH_TOKEN_FOR_CLIENT_ID", "answers a new access and refresh token", map[string]any{"clientId": "c", "refreshToken": "r"})
}

func TestACalForcedTokenRefreshAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_FORCE_REFRESH_USER_OAUTH_CLIENT", "answers a new access and refresh token", map[string]any{"clientId": "c", "userId": 1})
}

func TestACalProviderAccessTokenAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_FETCH_PROVIDER_ACCESS_TOKEN", "answers an access token", map[string]any{"clientId": "c"})
}

// Supabase's OAuth token endpoint answers an access and refresh token for a
// code or a refresh token.
func TestASupabaseTokenExchangeAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "supabase", "SUPABASE_EXCHANGE_OAUTH_TOKEN", "answers an access and refresh token", map[string]any{"client_id": "c", "grant_type": "refresh_token"})
}
