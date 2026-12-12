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

// The private link's update widens who may book (expiresAt, maxUsageCount) and
// answers the link's bookingUrl. With no row it was unproved, and a Card's
// count answered it once opened; its reviewed row asks on every call.
func TestCalPrivateLinkUpdateAsksEveryCall(t *testing.T) {
	tool := realTool{"cal", "CAL_UPDATE_PRIVATE_LINK", "widens a private booking link and answers it"}.managed()
	if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
		t.Fatalf("CAL_UPDATE_PRIVATE_LINK: %s by %q, want irreversible and reviewed from the table", c, by)
	}
	p, err := tool.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !asksEveryCall(p) {
		t.Errorf("CAL_UPDATE_PRIVATE_LINK: a Card's count answers it (%s=%v)", ClassParam, p[ClassParam])
	}
}

// Cal.com's booking reads are raised by the table, reviewed and marked as
// handing out a link, whatever the catalog's read-only mark says: each
// booking's uid cancels or moves it with no sign-in.
func TestCalBookingReadsAreReviewedHandOuts(t *testing.T) {
	for _, name := range []string{"CAL_FETCH_ALL_BOOKINGS", "CAL_RETRIEVE_BOOKING_DETAILS_BY_UID", "CAL_GET_TEAM_BOOKINGS"} {
		tool := realTool{"cal", name, "answers bookings with their uids"}.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s, marked read-only: %s by %q, want irreversible and reviewed from the table", name, c, by)
		}
	}
}
