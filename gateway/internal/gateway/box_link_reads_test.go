package gateway

import "testing"

// Box has no reviewed rows, so its tools are classed by the rules. In Box's
// API reference (box-openapi), a shared link's url with access "open" gives
// "access to this item to anyone with this link"; a zip download's
// download_url streams the items to whoever requests it while it's valid; a
// file request's url "can be shared with users to let them upload files to
// the associated folder"; and a file download answers the file, which the
// connection service stages behind a link that opens with no sign-in. Dropbox's
// shared link, its downloads and its file requests each ask every call;
// Box's run with no ask, and with the read-only mark its downloads and its
// file request read are plain reads.
func TestABoxSharedLinkOnAFileAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_ADD_SHARED_LINK_TO_FILE", "makes a link anyone can open", map[string]any{"file_id": "1"})
}

func TestABoxSharedLinkOnAFolderAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_ADD_SHARED_LINK_TO_FOLDER", "makes a link anyone can open", map[string]any{"folder_id": "1"})
}

func TestABoxSharedLinkChangeAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_UPDATE_SHARED_LINK_ON_FILE", "can open a link to anyone", map[string]any{"file_id": "1"})
}

func TestABoxFilesSharedLinkReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_SHARED_LINK_FOR_FILE", "answers the file's shared link", map[string]any{"file_id": "1"})
}

func TestABoxFoldersSharedLinkReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_SHARED_LINK_FOR_FOLDER", "answers the folder's shared link", map[string]any{"folder_id": "1"})
}

func TestABoxZipDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_CREATE_ZIP_DOWNLOAD", "answers a download_url", map[string]any{"items": "x"})
}

func TestABoxFileDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_DOWNLOAD_FILE", "answers a staged file link", map[string]any{"file_id": "1"})
}

func TestABoxZipArchiveDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_DOWNLOAD_ZIP_ARCHIVE", "answers a staged file link", map[string]any{"zip_download_id": "1"})
}

func TestABoxFileRequestReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_FILE_REQUEST", "answers a public upload link", map[string]any{"file_request_id": "1"})
}

func TestABoxFileRequestCopyAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_COPY_FILE_REQUEST", "makes a public upload link", map[string]any{"file_request_id": "1"})
}

func TestABoxFileRequestChangeAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_UPDATE_FILE_REQUEST", "can reopen a public upload link", map[string]any{"file_request_id": "1"})
}

// Box's thumbnail read answers the image itself, which the connection service
// stages and answers as a presigned URL that opens with no sign-in, as for
// every file a tool returns. Box's file download asks every call; its
// thumbnail runs free.
func TestABoxThumbnailReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_FILE_THUMBNAIL", "answers a thumbnail image", map[string]any{"file_id": "12345", "extension": "png"})
}
