package gateway

import "testing"

// Canva's export job result (GET /v1/exports/{exportId}) answers the
// export's download URLs, which in Canva's Connect reference "expire after
// 24 hours": anyone holding one downloads the design's pages, with no
// sign-in, for a day. The export job's start is held; this read of its
// result is floored at write with no ask, so a Card that opens it hands the
// links out on every call without the owner seeing it.
func TestACanvaExportJobResultAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "canva", "CANVA_GET_DESIGN_EXPORT_JOB_RESULT", "answers 24-hour download URLs of a design's export", map[string]any{"exportId": "e"})
}
