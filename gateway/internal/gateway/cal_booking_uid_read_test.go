package gateway

import "testing"

// A Cal.com booking's uid is its cancel and reschedule link: the attendee's
// email links are /booking/{uid}?cancel=true and /reschedule/{uid}, with no
// token beside the uid, and the cancel route takes a caller with no session,
// so a booking that isn't seated and doesn't turn cancelling off is cancelled
// by whoever holds its uid. Booking reads answer each uid, so they ask on
// every call, as Calendly's invitee links and Cal.com's private links do.
func TestACalBookingReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"CAL_FETCH_ALL_BOOKINGS", "CAL_RETRIEVE_BOOKING_DETAILS_BY_UID", "CAL_GET_TEAM_BOOKINGS"} {
		tool := realTool{"cal", name, "answers bookings with their uids"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}
