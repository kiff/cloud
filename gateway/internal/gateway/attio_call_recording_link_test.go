package gateway

import "testing"

// Attio's Get call recording answers video_url, in Attio's own reference "A
// short-lived URL for downloading the call recording's video", which "expires
// one hour after this response was generated": the video of a real call, with
// the people on it, on a link that opens with no Attio sign-in. It asks every
// call, as Zoom's recording links do.
func TestAnAttioCallRecordingReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "attio", "ATTIO_GET_CALL_RECORDING", "answers the recording's video download URL", map[string]any{"meeting_id": "m1", "call_recording_id": "r1"})
}

// It is held by its own row as a link hand-out, so the link is asked for on
// every call whatever the read-only mark says.
func TestAttioCallRecordingIsALinkHandOutRow(t *testing.T) {
	e, ok := tableEntry("attio", "ATTIO_GET_CALL_RECORDING")
	if !ok {
		t.Fatal("ATTIO_GET_CALL_RECORDING: no row in attio.json")
	}
	if e.handsOut != HandsOutLink {
		t.Errorf("ATTIO_GET_CALL_RECORDING: hands_out %v, want link", e.handsOut)
	}
}
