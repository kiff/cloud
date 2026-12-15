package gateway

import "testing"

// Batch 98: two reads the rules class a plain read whose answer hands
// something out past the account. Each needs a reviewed row, so it asks every
// call at an irreversible floor. Each test fails until its row is in.

// Notion: getting an Agent Skills plugin answers a temporary signed URL to a
// gzipped tar of the plugin directory: its plugin.json and, for each skill,
// the SKILL.md (a Notion page) and the files on the skill's Files property.
// Notion's own guide downloads it with a plain curl and no Authorization
// header; the signature rides in the query string and lasts an hour
// (X-Amz-Expires=3600). Whoever holds the URL reads the workspace's skill
// pages and files with no sign-in.
func TestANotionPluginDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "notion", "NOTION_GET_PLUGIN", "answers a signed URL to the plugin's archive", map[string]any{"plugin_id": "pl_1"})
}

// HubSpot: introspecting the connection's access token
// (GET /oauth/v1/access-tokens/{token}) answers its scopes and owner, and
// in HubSpot's reference the answer's token field is the access token
// itself. Whoever holds it acts in the HubSpot account with the
// connection's scopes until it expires: a credential, not a read.
func TestAHubSpotTokenIntrospectionAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "hubspot", "HUBSPOT_LIST_GRANTED_SCOPES", "introspects the connection's access token", map[string]any{})
}
