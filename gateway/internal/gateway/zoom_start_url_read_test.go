package gateway

import "testing"

// Zoom's Get a Meeting and Get a Webinar answer start_url, the host's start
// link, freshly signed with the host's zak token on each read. Whoever holds
// it starts the meeting as its host, with no sign-in, until the token
// expires (two hours for a regular user). So reading one hands out the
// host's seat, and each read asks on every call.
func TestAZoomMeetingReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"ZOOM_GET_A_MEETING", "ZOOM_GET_A_WEBINAR"} {
		tool := realTool{"zoom", name, "answers the host's start link"}.managed()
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
