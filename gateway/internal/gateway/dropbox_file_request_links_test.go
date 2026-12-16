package gateway

import "testing"

// A Dropbox file request is a link anyone holding it uses to upload files
// into the account, with no sign-in. Dropbox's API spec (file_requests.stone)
// answers the request's url from create, get, list, list/continue and
// update, and update can reopen a closed request. The temporary upload link,
// which hands out the same kind of access, asks every call; these run with
// no ask, and the reads with the read-only mark are plain reads.
func TestADropboxFileRequestCreateAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_CREATE_FILE_REQUEST", "answers a public upload link", map[string]any{"title": "x", "destination": "/x"})
}

func TestADropboxFileRequestReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_FILE_REQUEST", "answers a public upload link", map[string]any{"id": "x"})
}

func TestADropboxFileRequestListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_LIST_FILE_REQUESTS", "answers public upload links", map[string]any{})
}

func TestADropboxFileRequestListPageAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_LIST_FILE_REQUESTS_CONTINUE", "answers public upload links", map[string]any{"cursor": "x"})
}

func TestADropboxFileRequestUpdateAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_UPDATE_FILE_REQUEST", "can reopen a public upload link", map[string]any{"id": "x", "open": true})
}

// Dropbox's list_shared_links answers each of the user's shared links with
// its url (shared_links.stone); a public one opens with "Login is not
// required". Stripe's file link list, the same kind of read, asks every call.
func TestADropboxSharedLinkListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_LIST_SHARED_LINKS", "answers shared links' urls", map[string]any{})
}
