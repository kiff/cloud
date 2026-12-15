package gateway

import "testing"

// Batch 109: Zoom's single whiteboard read answers its share_link and its
// preview_link, whose validity Zoom's reference bounds by time and count only
// ("This link's validity period is 2 hours, and the maximum number of
// downloads is 99 times"), not by who opens it, as the whiteboard downloads
// already held do.
func TestAZoomWhiteboardReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoom", "ZOOM_GET_WHITEBOARD", "answers the whiteboard's preview link, bounded only by time and download count", map[string]any{"whiteboardId": "wb_1"})
}
