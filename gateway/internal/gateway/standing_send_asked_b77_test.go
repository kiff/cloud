package gateway

import "testing"

// The rows asked about beside batch 77, each floored at irreversible with no
// "It only reads": a webhook's filters widened or a suspended one resumed
// (both send more outside from then on), Shopify's older webhook tools and
// its EventBridge update, Cal.com's platform client webhook, and Supabase's
// new secret key and its legacy keys turned back on.
func TestTheAskedBatch77ToolsFloorAtIrreversible(t *testing.T) {
	for _, c := range []struct{ app, name, does string }{
		{"asana", "ASANA_UPDATE_WEBHOOK", "changes a webhook's filters"},
		{"wrike", "WRIKE_UPDATE_WEBHOOK_STATE", "resumes a suspended webhook"},
		{"shopify", "SHOPIFY_CREATE_WEBHOOK", "subscribes an address to the store's events"},
		{"shopify", "SHOPIFY_MODIFY_EXISTING_WEBHOOK", "moves a webhook to another address"},
		{"shopify", "SHOPIFY_UPDATE_EVENT_BRIDGE_WEBHOOK_SUBSCRIPTION", "moves an EventBridge subscription"},
		{"cal", "CAL_CREATE_OAUTH_CLIENT_WEBHOOK_CONFIGURATION", "subscribes a URL to a platform client's events"},
		{"supabase", "SUPABASE_ALPHA_CREATE_API_KEY", "makes a secret key"},
		{"supabase", "SUPABASE_UPDATE_PROJECT_LEGACY_API_KEYS", "turns the legacy keys back on"},
	} {
		standingSendFloorsIrreversible(t, c.app, c.name, c.does)
	}
}
