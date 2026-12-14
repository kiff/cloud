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
