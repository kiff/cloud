package gateway

import "testing"

// Batch 110: Zoom's upcoming meetings list answers each meeting's join_url
// with its passcode (Zoom's reference: "passcode string — The meeting
// passcode."): whoever holds the two joins the account's meetings.
func TestAZoomUpcomingMeetingsListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoom", "ZOOM_LIST_UPCOMING_MEETINGS", "answers each meeting's join link with its passcode", map[string]any{"userId": "me"})
}

// Batch 110: Zoom's meeting invitation answers the invitation's text, which
// carries the join link with its passcode embedded (?pwd=) and the passcode
// itself (Zoom's reference example: "Join Zoom Meeting ...?pwd=... Passcode:").
func TestAZoomMeetingInvitationAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoom", "ZOOM_GET_MEETING_INVITATION", "answers the join link with its passcode", map[string]any{"meetingId": "1"})
}
