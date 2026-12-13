package gateway

import "testing"

// Google Slides' presentations.get and presentations.pages.get answer each
// page whole, and a page's picture fill carries contentUrl, which Google's
// Slides API reference says has "a default lifetime of 30 minutes" and is
// "tagged with the account of the requester. Anyone with the URL effectively
// accesses the picture as the original requester." So the read hands out a
// link that opens the picture with no sign-in, as the page thumbnail's
// contentUrl does by its reviewed row: the person can't say it only reads.
func TestAGoogleSuperPresentationGetGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "googlesuper", "GOOGLESUPER_PRESENTATIONS_GET", "GOOGLESUPER_PRESENTATIONS_PAGES_GET")
}
