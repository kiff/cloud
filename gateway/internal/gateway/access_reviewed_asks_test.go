package gateway

import "testing"

// handsOutOnReview are reviewed tools whose call gives its caller a
// credential or a link that lets its holder in with no sign-in. Each is
// irreversible in its app's table, and a review of what it does is no
// reason for a Card's count to answer it: whoever holds what it hands out
// is in, whatever the Card says.
var handsOutOnReview = []realTool{
	{"shopify", "SHOPIFY_CREATE_STOREFRONT_ACCESS_TOKEN", "makes a storefront token for another holder"},
	{"shopify", "SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS", "answers the storefront tokens themselves"},
	{"shopify", "SHOPIFY_CREATE_DELEGATE_ACCESS_TOKEN", "makes an access token for another holder"},
	{"shopify", "SHOPIFY_CREATE_CUSTOMER_ACCOUNT_ACTIVATION_URL", "makes a link that activates an account"},
	{"shopify", "SHOPIFY_GET_BULK_OPERATION", "answers a signed download link to the export"},
	{"agent-mail", "AGENT_MAIL_CREATE_INBOX_API_KEY", "makes a key that reads and sends as the inbox"},
	{"agent-mail", "AGENT_MAIL_GET_DOMAIN_SETUP_LINK", "answers a link into the domain's DNS setup"},
	{"google-analytics", "GOOGLE_ANALYTICS_LIST_MEASUREMENT_PROTOCOL_SECRETS", "answers the property's secrets"},
	{"googlesuper", "GOOGLESUPER_LIST_MEASUREMENT_PROTOCOL_SECRETS", "answers the property's secrets"},
	{"stripe", "STRIPE_CREATE_TERMINAL_CONNECTION_TOKEN", "makes a connection token for a reader"},
	{"quickbooks", "QUICKBOOKS_GET_ATTACHABLE", "answers a temporary download link"},
	{"slack", "SLACK_ENABLE_PUBLIC_SHARING_OF_A_FILE", "gives a file a public link"},
	{"slack", "SLACK_RTM_CONNECT", "answers a stream URL with no sign-in"},
	{"slack", "SLACK_RESERVE_FILE_UPLOAD", "answers an upload URL with no sign-in"},
}

// asksEveryCall says KIFF holds the call for its owner each time, whatever a
// Card counts: the tool's own ask (which no count answers), money (which
// always asks), or an irreversible class that rests neither on review nor
// on an unproved write (which a Card's count answers only for those two).
func asksEveryCall(p map[string]any) bool {
	if own, _ := p[OwnerAskParam].(string); own != "" {
		return true
	}
	switch p[ClassParam] {
	case string(ClassMoney):
		return true
	case string(ClassIrreversible):
		reviewed, _ := p[ClassReviewedParam].(bool)
		return !reviewed && p[ClassByParam] != ClassByUnproved
	}
	return false
}

// A Card that opens such a tool and counts 50 calls a day still has every
// call held for its owner: the managed call's parameters to KIFF say so.
func TestAReviewedToolThatHandsOutAccessAsksOnEveryCall(t *testing.T) {
	for _, rt := range handsOutOnReview {
		tool := rt.managed()
		if c, _ := tool.ClassBy(); c != ClassIrreversible || !tool.classReviewed(c) {
			t.Fatalf("%s %s: not a reviewed irreversible tool (%s); the plant needs one", rt.app, rt.name, c)
		}
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s %s (%s): a Card's count answers it (%s=%v %s=%v %s=%v)", rt.app, rt.name, rt.does,
				ClassParam, p[ClassParam], ClassReviewedParam, p[ClassReviewedParam], OwnerAskParam, p[OwnerAskParam])
		}
	}
	// The control: an unreviewed name that hands out a link asks every call
	// today, from its name alone.
	if p, _ := (realTool{"box", "BOX_GET_SHARED_LINK", ""}).managed().params(map[string]any{}); !asksEveryCall(p) {
		t.Errorf("control: BOX_GET_SHARED_LINK is answered by a count: %v", p)
	}
}
