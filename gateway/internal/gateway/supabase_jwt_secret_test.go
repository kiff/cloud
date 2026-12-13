package gateway

import "testing"

// Supabase's Management API answers a project's PostgREST settings with its
// jwt_secret. Supabase says that one shared secret signs "the anon and
// service_role keys, all user access tokens": whoever holds it makes a token
// for any role. It hands a credential out, so it is no plain read, even with
// the vendor's read-only mark.
func TestASupabaseJWTSecretIsNotAPlainRead(t *testing.T) {
	rt := realTool{"supabase", "SUPABASE_GET_PROJECT_POSTGREST_CONFIG", "answers the project's jwt_secret"}
	tl := rt.managed()
	tl.ReadOnly = true
	if c, why := tl.ClassBy(); !c.Gated() {
		t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
	}
}
