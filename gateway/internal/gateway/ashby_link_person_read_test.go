package gateway

import "testing"

// Ashby's AI Notetaker transcript read answers transcriptUrl, a pre-signed
// URL to the transcript's JSON that opens with no sign-in for 5 minutes.
// Its synchronous report read answers a presigned S3 URL to the report's
// data when asked for the url result style, and also for any completed
// report over the inline cap, whatever was asked. Either link opens the data
// to whoever holds it, so the person may not say these only read.
func TestAnAshbyTranscriptOrReportLinkGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "ashby", "ASHBY_INFO_NOTETAKER_TRANSCRIPT", "ASHBY_SYNCHRONOUS_REPORT")
}
