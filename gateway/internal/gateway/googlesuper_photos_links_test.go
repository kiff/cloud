package gateway

import "testing"

// Google Super's Photos reads are the same Library API calls as Google
// Photos' own (mediaItems.list and search, albums.get and list), tagged
// read-only alike: each answers a media item's baseUrl or an album's
// coverPhotoBaseUrl, which in Google's reference "remain active for 60
// minutes" with no sign-in asked (only the Picker API's need an
// Authorization header). Google Photos' four have reviewed rows that hand out
// a link; under Google Super they're plain reads, answered by a Card's count.
func TestAGoogleSuperPhotosListOrAlbumReadAsksEveryCall(t *testing.T) {
	names := []string{"GOOGLESUPER_LIST_MEDIA_ITEMS", "GOOGLESUPER_SEARCH_MEDIA_ITEMS", "GOOGLESUPER_GET_ALBUM", "GOOGLESUPER_LIST_ALBUMS"}
	linkAnsweringReadIsReviewed(t, "googlesuper", names...)
	for _, name := range names {
		for _, readOnly := range []bool{false, true} {
			tool := realTool{"googlesuper", name, ""}.managed()
			tool.ReadOnly = readOnly
			p, err := tool.params(map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s (read-only %v): a Card's count answers it, but each call can hand out a no-sign-in link to the photos: %v", name, readOnly, p)
			}
		}
	}
}
