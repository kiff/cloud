package gateway

import "testing"

// Ashby's report.generate is report.synchronous run in two steps: start, then
// poll with the requestId it answered. A completed poll answers the same
// reportData as the synchronous read: with resultStyle url, a "short-lived
// presigned download URL" (the tool's own description), and above the inline
// cap the same URL-shaped data under the default style. Anyone holding it
// downloads the report's rows with no sign-in while it lasts. The synchronous
// read's reviewed row makes it hands_out link and asks every call; under the
// generate name, with no row, the rule calls it a write and it runs within a
// Card's count, no per-call ask.
func TestAnAshbyGeneratedReportReadAsksEveryCall(t *testing.T) {
	for _, args := range []map[string]any{
		{"reportId": "r"},
		{"reportId": "r", "requestId": "q"},
		{"reportId": "r", "requestId": "q", "resultStyle": "url"},
		{"reportId": "r", "requestId": "q", "resultStyle": "inline"},
	} {
		for _, readOnly := range []bool{false, true} {
			tool := realTool{"ashby", "ASHBY_GENERATE_REPORT", "answers a presigned report download URL"}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(args)
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("ASHBY_GENERATE_REPORT %v (readOnly %v): class %v, ask %v: a Card's count answers a no-sign-in report link", args, readOnly, p[ClassParam], p[OwnerAskParam])
			}
		}
	}
}
