package gateway

import "testing"

// accessReadsServedAsReads are managed tools marked read-only whose answer
// lets its holder in: an auth config with its SMTP password and its sign-in
// providers' client secrets, a link that connects a payment account to the
// team, an attachment URL that opens with no sign-in, a project's client
// keys, and repository upload tokens. Sent with the read-only mark, KIFF
// must not class one as a read, and every call asks its owner.
var accessReadsServedAsReads = []realTool{
	{"supabase", "SUPABASE_GET_AUTH_CONFIG", "answers the SMTP password and client secrets"},
	{"supabase", "SUPABASE_GET_PROJECT_SIGNING_KEYS", "may answer an HS256 key's shared secret"},
	{"cal", "CAL_GET_STRIPE_CONNECT_URL", "answers a link that connects a payment account"},
	{"wrike", "WRIKE_GET_ATTACHMENTS_URL", "answers a URL that opens with no sign-in"},
	{"sentry", "SENTRY_LIST_AN_ORGANIZATION_S_CLIENT_KEYS", "answers client keys"},
	{"sentry", "SENTRY_RETRIEVE_PROJECT_KEYS_BY_ORG_AND_PROJECT", "answers client keys"},
	{"sentry", "SENTRY_RETRIEVE_PROJECT_KEY_DETAILS", "answers a client key"},
	{"sentry", "SENTRY_RETRIEVE_PAGINATED_REPOSITORY_TOKENS", "answers upload tokens"},
	{"zendesk", "ZENDESK_GET_ATTACHMENT", "answers a content_url that opens with no sign-in"},
	{"linkedin", "LINKEDIN_GET_IMAGE", "answers a signed downloadUrl"},
	{"linkedin", "LINKEDIN_GET_IMAGES", "answers signed downloadUrls"},
	{"linkedin", "LINKEDIN_GET_VIDEOS", "answers signed downloadUrls"},
}

func TestReadsThatAnswerACredentialOrALinkAreNeverPlainReads(t *testing.T) {
	for _, rt := range accessReadsServedAsReads {
		tool := rt.managed()
		tool.ReadOnly = true
		if c, _ := tool.ClassBy(); c == ClassRead {
			t.Errorf("%s %s (%s): classed a read", rt.app, rt.name, rt.does)
			continue
		}
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s %s (%s): a Card's count answers it", rt.app, rt.name, rt.does)
		}
	}
}
