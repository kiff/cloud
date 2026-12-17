package gateway

import "testing"

// supabaseCredentialReads can answer a secret. The read-only query runs as
// supabase_read_only_user, which Supabase's access control page says "has the
// predefined Postgres role pg_read_all_data": it reads every table, the auth
// schema's refresh tokens and MFA secrets among them. A third-party auth
// integration answers its custom and resolved JWKS, which Supabase's reference
// doesn't show to be public keys only, so it's held as the signing keys read
// is until a live read shows otherwise. Each asks every call.
var supabaseCredentialReads = []string{
	"SUPABASE_RUN_READ_ONLY_QUERY",
	"SUPABASE_ALPHA_GET_THIRD_PARTY_INTEGRATION", "SUPABASE_ALPHA_LIST_THIRD_PARTY_AUTH_INTEGRATIONS",
}

// supabaseHeldReads answer no credential and no file link: the project's
// network, SSL and subdomain settings, a CORS preflight's headers, and rows or
// a function's result from the person's own exposed schemas. Their names have
// no verb a rule knows, so without a row each is held as unknown and asked on
// every call; held by review, a Card's count answers it.
var supabaseHeldReads = []string{
	"SUPABASE_BETA_CHECK_VANITY_SUBDOMAIN_AVAILABILITY", "SUPABASE_BETA_GET_PROJECT_NETWORK_BANS",
	"SUPABASE_BETA_GET_PROJECT_NETWORK_RESTRICTIONS", "SUPABASE_BETA_GET_PROJECT_SSL_ENFORCEMENT_CONFIG",
	"SUPABASE_BETA_GET_VANITY_SUBDOMAIN_CONFIG",
	"SUPABASE_HANDLE_RESUMABLE_UPLOAD_SIGN_OPTIONS", "SUPABASE_HANDLE_RESUMABLE_UPLOAD_SIGN_OPTIONS_WITH_ID",
	"SUPABASE_SELECT_FROM_TABLE", "SUPABASE_INVOKE_READ_ONLY_FUNCTION",
}

func supabaseTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "supabase", ReadOnly: readOnly, Universal: true}
}

func TestEachSupabaseReadThatCanAnswerASecretAsksEveryCall(t *testing.T) {
	if len(supabaseCredentialReads) != 3 {
		t.Fatalf("%d credential reads, want 3", len(supabaseCredentialReads))
	}
	for _, n := range supabaseCredentialReads {
		for _, ro := range []bool{true, false} {
			tool := supabaseTool(n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("supabase", n); !ok || tt.handsOut != HandsOutCredential {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutCredential)
		}
	}
}

func TestEachHeldSupabaseReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(supabaseHeldReads) != 9 {
		t.Fatalf("%d held reads, want 9", len(supabaseHeldReads))
	}
	for _, n := range supabaseHeldReads {
		tool := supabaseTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := supabaseTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
