package gateway

import "testing"

// mailchimpHeldReads answer no token, no file and no link that opens without
// Mailchimp's sign-in: an abuse report's subscriber, a campaign's advice, the
// health check, a tracking-script check with no body, a template's default
// content, and a subscriber's recent activity. Their names have no verb a rule
// knows, so without a row each is held as unknown and asked on every call;
// held by review, a Card's count answers it.
var mailchimpHeldReads = []string{
	"MAILCHIMP_CAMPAIGN_ABUSE_REPORT_DETAILS", "MAILCHIMP_CAMPAIGN_STATISTICS_FEEDBACK", "MAILCHIMP_PING",
	"MAILCHIMP_VERIFY_CONNECTED_SITE_SCRIPT", "MAILCHIMP_VIEW_DEFAULT_CONTENT",
	"MAILCHIMP_VIEW_RECENT_ACTIVITY", "MAILCHIMP_VIEW_RECENT_ACTIVITY50",
}

func mailchimpTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "mailchimp", ReadOnly: readOnly, Universal: true}
}

func TestEachHeldMailchimpReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(mailchimpHeldReads) != 7 {
		t.Fatalf("%d held reads, want 7", len(mailchimpHeldReads))
	}
	for _, n := range mailchimpHeldReads {
		tool := mailchimpTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := mailchimpTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
