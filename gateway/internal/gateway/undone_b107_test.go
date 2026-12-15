package gateway

import "testing"

// Batch 107: Zoom's list of a user's cloud recordings answers each meeting's
// share_url and recording_play_passcode, which Zoom's reference says to splice
// into share_url or play_url (?pwd=) to play the recording, as the single
// meeting's recordings read does.
func TestAZoomRecordingsListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoom", "ZOOM_LIST_ALL_RECORDINGS", "answers each recording's share link with its passcode", map[string]any{"userId": "me"})
}
