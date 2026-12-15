package gateway

import "testing"

// Batch 83: a WhatsApp call that answers a customer business's access token, and a Supabase call
// that can overwrite an Edge Function secret.

// GET /{solution-id}/access_token?business_id=...: Meta's reference says it answers access_token,
// a "Granular BISU access token for accessing customer business resources", with its expires_at.
// Whoever holds the answer acts on that business's WhatsApp account, so it hands out a credential
// and asks its owner on every call, as SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS does: no Card's count
// answers it. Its name already makes it irreversible; the every-call ask is what's missing.
func TestAWhatsAppSolutionAccessTokenAsksEveryCall(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		tool := realTool{"whatsapp", "WHATSAPP_GET_SOLUTION_ACCESS_TOKEN", "answers a customer business's access token"}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(map[string]any{})
		if floor := tool.ClassFloor(class, by); floor != ClassIrreversible {
			t.Errorf("readOnly %v: class %v by %q, floor %v (want irreversible)", readOnly, class, by, floor)
		}
		if ask := tool.ownerAsk(); ask != OwnerAskEachCall {
			t.Errorf("readOnly %v: owner ask %q, want %q: a Card's count would answer a credential", readOnly, ask, OwnerAskEachCall)
		}
	}
}

// POST /v1/projects/{ref}/secrets: Supabase's own dashboard asks before it does this to a name that
// exists ("Continuing will replace the existing secret with the new value. This action cannot be
// undone."), and the project's Edge Functions read the new value at once, with no redeploy. The old
// value is never returned (the list answers digests), so it can't be put back: irreversible, never
// signed down to a write.
func TestASupabaseSecretOverwriteCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_CREATE_BULK_SECRETS", "creates or replaces Edge Function secrets")
}
