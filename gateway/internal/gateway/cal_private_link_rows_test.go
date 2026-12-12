package gateway

import "testing"

// Cal.com's two private-link reads are raised by the table, reviewed and
// marked as handing out a link, whatever the catalog's read-only mark says:
// each link's bookingUrl books an invite-only event type with no sign-in.
func TestCalPrivateLinkReadsAreReviewedHandOuts(t *testing.T) {
	for _, name := range []string{"CAL_GET_PRIVATE_LINKS", "CAL_GET_EVENT_TYPE_PRIVATE_LINKS"} {
		tool := realTool{"cal", name, "answers private booking links"}.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s, marked read-only: %s by %q, want irreversible and reviewed from the table", name, c, by)
		}
	}
}
