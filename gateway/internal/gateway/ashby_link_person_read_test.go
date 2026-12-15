package gateway

import "testing"

// Ashby's AI Notetaker transcript read answers transcriptUrl, a pre-signed
// URL to the transcript's JSON that opens with no sign-in for 5 minutes.
// Its synchronous report read answers a presigned S3 URL to the report's
// data when asked for the url result style, and also for any completed
// report over the inline cap, whatever was asked. Its file read answers a
// download URL on S3 for a candidate's file. Each link opens the data to
// whoever holds it, so the person may not say these only read.
func TestAnAshbyTranscriptOrReportLinkGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "ashby", "ASHBY_INFO_NOTETAKER_TRANSCRIPT", "ASHBY_SYNCHRONOUS_REPORT", "ASHBY_GET_FILE_INFO")
}

// Held by their reviewed rows: each asks its owner on every call, whatever a
// Card counts, and the answer is known as a link handed out.
func TestAnAshbyTranscriptOrReportLinkAsksEveryCall(t *testing.T) {
	for _, slug := range []string{"ASHBY_INFO_NOTETAKER_TRANSCRIPT", "ASHBY_SYNCHRONOUS_REPORT", "ASHBY_GET_FILE_INFO"} {
		tool := realTool{"ashby", slug, "answers a presigned link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if p[OwnerAskParam] != "each_call" || p[ClassByParam] == ClassByUnknown {
			t.Errorf("%s: not held by a reviewed hands_out row (%s=%v %s=%v)", slug, OwnerAskParam, p[OwnerAskParam], ClassByParam, p[ClassByParam])
		}
	}
}
