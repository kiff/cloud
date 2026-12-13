package gateway

import "testing"

// Zoom's Create a meeting answers the new meeting's start_url, the host's
// start link signed with the host's zak token, as Get a Meeting does: each
// create hands the caller the host's seat for the meeting it made, as
// Calendly's scheduling link creates hand out a booking. So it asks on
// every call.
func TestAZoomMeetingCreateAsksEveryCall(t *testing.T) {
	tool := realTool{"zoom", "ZOOM_CREATE_A_MEETING", "creates a meeting and answers its host's start link"}.managed()
	p, err := tool.params(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !asksEveryCall(p) {
		t.Errorf("ZOOM_CREATE_A_MEETING: a Card's count answers it (%s=%v)", ClassParam, p[ClassParam])
	}
}
