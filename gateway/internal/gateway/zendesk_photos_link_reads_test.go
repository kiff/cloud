package gateway

import "testing"

// Zendesk's ticket and request comments answer each attachment with its
// content_url, the same link ZENDESK_GET_ATTACHMENT answers: it opens the
// file with no sign-in unless the account turned on private attachments, a
// setting KIFF can't see.
func TestAZendeskCommentReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "zendesk", "ZENDESK_GET_TICKET_COMMENTS", "ZENDESK_GET_REQUEST_COMMENTS", "ZENDESK_GET_REQUESTS_COMMENT")
}

// Google Photos' list and search answer each media item's baseUrl, and its
// album reads each album's coverPhotoBaseUrl: the same kind of link as
// GOOGLEPHOTOS_BATCH_GET_MEDIA_ITEMS answers, pointing at the bytes.
func TestAGooglePhotosListOrAlbumReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "googlephotos", "GOOGLEPHOTOS_LIST_MEDIA_ITEMS", "GOOGLEPHOTOS_SEARCH_MEDIA_ITEMS", "GOOGLEPHOTOS_GET_ALBUM", "GOOGLEPHOTOS_LIST_ALBUMS")
}

// Each row holds its read: asked every call, and the person may not say it
// only reads.
func TestACommentOrPhotoLinkReadAsksEveryCall(t *testing.T) {
	for _, rt := range []realTool{
		{"zendesk", "ZENDESK_GET_TICKET_COMMENTS", ""}, {"zendesk", "ZENDESK_GET_REQUEST_COMMENTS", ""}, {"zendesk", "ZENDESK_GET_REQUESTS_COMMENT", ""},
		{"googlephotos", "GOOGLEPHOTOS_LIST_MEDIA_ITEMS", ""}, {"googlephotos", "GOOGLEPHOTOS_SEARCH_MEDIA_ITEMS", ""},
		{"googlephotos", "GOOGLEPHOTOS_GET_ALBUM", ""}, {"googlephotos", "GOOGLEPHOTOS_LIST_ALBUMS", ""},
	} {
		tool := rt.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		c, by := tool.ClassBy()
		if !asksEveryCall(p) || tool.PersonMaySayRead(c, by) {
			t.Errorf("%s: not held by its hands_out row", rt.name)
		}
	}
}
