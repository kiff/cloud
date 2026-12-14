package gateway

import "testing"

// Each of these answers a live credential: a leaked secret's literal, or an
// access or refresh token. Whoever holds what it returns acts with no sign-in
// until it's revoked, so each asks every call at an irreversible floor,
// read-only or not, as its held twin does, and its own reviewed row says so.
// GitHub's alert reads ask whatever hide_secret says: the call is the same
// either way, and a missing argument reads as the widest value.
func TestEachCredentialAnswerAsksLikeItsTwin(t *testing.T) {
	for _, c := range []struct {
		app, name, twinApp, twin string
		args                     map[string]any
	}{
		{"github", "GITHUB_LIST_SECRET_SCANNING_ALERTS_FOR_A_REPOSITORY", "github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", map[string]any{"owner": "o", "repo": "r", "validity": "active"}},
		{"github", "GITHUB_LIST_SECRET_SCANNING_ALERTS_FOR_A_REPOSITORY", "github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", map[string]any{"owner": "o", "repo": "r", "hide_secret": true}},
		{"github", "GITHUB_SECRET_SCANNING_GET_ALERT", "github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", map[string]any{"owner": "o", "repo": "r", "alert_number": 1, "hide_secret": false}},
		{"github", "GITHUB_SECRET_SCANNING_LIST_ALERTS_FOR_ORG", "github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_AN_ORGANIZATION", map[string]any{"org": "o"}},
		// Cal.com's table has no credential row of its own yet: the twin is
		// Supabase's API key read, the credential row this rule was written on.
		{"cal", "CAL_REFRESH_OAUTH_TOKEN_FOR_CLIENT_ID", "supabase", "SUPABASE_GET_PROJECT_API_KEY", map[string]any{"clientId": "c", "refreshToken": "r"}},
		{"cal", "CAL_FORCE_REFRESH_USER_OAUTH_CLIENT", "supabase", "SUPABASE_GET_PROJECT_API_KEY", map[string]any{"clientId": "c", "userId": 1}},
		{"cal", "CAL_FETCH_PROVIDER_ACCESS_TOKEN", "supabase", "SUPABASE_GET_PROJECT_API_KEY", map[string]any{"clientId": "c"}},
		{"supabase", "SUPABASE_EXCHANGE_OAUTH_TOKEN", "supabase", "SUPABASE_GET_PROJECT_API_KEY", map[string]any{"client_id": "c", "grant_type": "refresh_token"}},
	} {
		for _, at := range []struct{ app, name string }{{c.twinApp, c.twin}, {c.app, c.name}} {
			row, ok := tableEntry(at.app, at.name)
			if !ok || row.class != ClassIrreversible || row.handsOut != HandsOutCredential {
				t.Errorf("%s %s: want a reviewed irreversible row that hands out a credential, got %v (found %v)", at.app, at.name, row, ok)
			}
		}
		readHandsOutAsksEveryCall(t, c.app, c.name, "answers a live credential", c.args)
	}
}
