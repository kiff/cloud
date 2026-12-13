package gateway

import "testing"

// Google Slides' page thumbnail read answers contentUrl, which Google's
// reference says "has a default lifetime of 30 minutes" and is "tagged with
// the account of the requester. Anyone with the URL effectively accesses the
// image as the original requester." So whoever holds the link sees the slide
// with no sign-in, as with Dropbox's temporary link: each tool that calls it
// asks on every call, by a reviewed row.
func TestASlidesThumbnailReadAsksEveryCall(t *testing.T) {
	for _, c := range [][2]string{
		{"googledrive", "GOOGLEDRIVE_GET_PRESENTATION_PAGE_THUMBNAIL"},
		{"googlesuper", "GOOGLESUPER_GET_PRESENTATION_PAGE_THUMBNAIL"},
		{"googlesuper", "GOOGLESUPER_GET_PAGE_THUMBNAIL2"},
	} {
		tool := realTool{c[0], c[1], "answers a no-sign-in thumbnail link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != "each_call" {
			t.Errorf("%s: not held by a reviewed hands_out row (%s=%v %s=%v)", c[1], ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam])
		}
	}
}
