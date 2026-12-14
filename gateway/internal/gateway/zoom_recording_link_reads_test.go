package gateway

import "testing"

// Zoom's meeting recordings answer each recording file's play_url beside the
// recording's passcode "to be used in the URL" (recording_play_passcode),
// and with include_fields "the JWT token to download the meeting's
// recording" (download_access_token), in Zoom's reference. The transcript
// read answers the transcript as a file, which the connection service stages
// as a presigned URL, as it does a download's.
func TestAZoomRecordingOrTranscriptReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "zoom", "ZOOM_GET_MEETING_RECORDINGS", "ZOOM_GET_MEETING_TRANSCRIPT")
}

// Zoom's file downloads (a recording's file, an imported whiteboard file, a
// whiteboard's export and its session activity) answer the file as the connection service's
// presigned URL, as every other app's download rows say: KIFF holds them, and
// the person may never say they only read.
func TestAZoomDownloadIsNeverSaidToOnlyRead(t *testing.T) {
	for _, name := range []string{"ZOOM_DOWNLOAD_RECORDING_FILE", "ZOOM_DOWNLOAD_IMPORTED_WHITEBOARD_FILE", "ZOOM_DOWNLOAD_WHITEBOARD_EXPORT", "ZOOM_DOWNLOAD_WHITEBOARD_SESSION_ACTIVITY"} {
		tool := realTool{"zoom", name, ""}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		c, by := tool.ClassBy()
		if !asksEveryCall(p) || tool.PersonMaySayRead(c, by) {
			t.Errorf("%s: the person may say it only reads, though it answers a link that opens the file with no sign-in", name)
		}
	}
}
