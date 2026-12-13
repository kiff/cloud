package gateway

import "testing"

// Supabase's auth config read answers the project's OAuth client secrets,
// SMTP password, SMS provider tokens and hook secrets, and its pgsodium
// config read answers the root encryption key (Supabase's management API
// spec, the 200 answers of /v1/projects/{ref}/config/auth and
// /v1/projects/{ref}/pgsodium). Each hands out a credential, so the person
// can't say it only reads: it gets no read floor and asks every call.
func TestASupabaseSecretConfigReadGetsNoPersonRead(t *testing.T) {
	for _, name := range []string{"SUPABASE_GETS_PROJECT_S_AUTH_CONFIG", "SUPABASE_BETA_GET_PROJECT_PGSODIUM_CONFIG"} {
		tool := realTool{"supabase", name, ""}.managed()
		tool.ReadOnly = true
		c, by := tool.ClassBy()
		if tool.PersonMaySayRead(c, by) {
			t.Errorf("%s (%s by %q): the person may say it only reads, but its answer carries a secret", name, c, by)
		}
	}
}
