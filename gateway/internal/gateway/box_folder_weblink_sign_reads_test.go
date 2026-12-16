package gateway

import "testing"

// Box's shared link update on a folder answers the folder's shared_link, whose
// url opens the folder for anyone when its access is open. The same update on
// a file asks every call; the folder's runs free.
func TestABoxFolderSharedLinkUpdateAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_UPDATE_SHARED_LINK_ON_FOLDER", "answers the folder's shared link", map[string]any{"folder_id": "12345", "shared_link": map[string]any{"access": "open"}})
}

// A web link's shared link, added or updated, answers its url, which opens the
// web link's target for anyone when its access is open.
func TestABoxWebLinkSharedLinkAddAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_ADD_SHARED_LINK_TO_WEB_LINK", "answers the web link's shared link", map[string]any{"web_link_id": "12345", "shared_link": map[string]any{"access": "open"}})
}

func TestABoxWebLinkSharedLinkUpdateAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_UPDATE_SHARED_LINK_ON_WEB_LINK", "answers the web link's shared link", map[string]any{"web_link_id": "12345", "shared_link": map[string]any{"access": "open"}})
}

// A Box Sign request's signers carry embed_url, in Box's reference the "URL to
// direct a signer to for signing", answered for an embedded signer: whoever
// holds it signs as that signer. Both reads answer it and run free.
func TestABoxSignRequestReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_BOX_SIGN_REQUEST", "answers a signer's signing link", map[string]any{"sign_request_id": "12345"})
}

func TestABoxSignRequestListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_LIST_BOX_SIGN_REQUESTS", "answers each signer's signing link", map[string]any{})
}
