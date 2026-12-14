package gateway

import "testing"

// Each tool below answers with a file. The connection service stages every
// file a tool returns and answers a presigned URL to it that opens with no
// sign-in (fileDownloadGetsNoPersonRead), so each hands out a link, as its
// held twin does: DROPBOX_DOWNLOAD_ZIP, ONE_DRIVE_DOWNLOAD_ITEM_THUMBNAIL,
// ONE_DRIVE_DOWNLOAD_ITEM_AS_FORMAT and GOOGLEDRIVE_DOWNLOAD_FILE ask every
// call. In Dropbox's API spec each Dropbox route here is a content-host
// "download" route: its answer is the file itself.

// files/download: "Download a file ... and return downloadable content".
func TestADropboxReadFileAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_READ_FILE", "answers the file it downloads", map[string]any{"path": "/a.pdf"})
}

// files/get_thumbnail: the image, scaled down.
func TestADropboxThumbnailAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_THUMBNAIL", "answers the thumbnail file", map[string]any{"path": "/a.jpg"})
}

// files/get_thumbnail_v2, by path or by a shared link.
func TestADropboxThumbnailV2AsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_THUMBNAIL_V2", "answers the thumbnail file", map[string]any{"resource_type": "path", "path": "/a.jpg"})
}

// files/get_preview: a PDF or HTML rendering of the file's content.
func TestADropboxFilePreviewAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_FILE_PREVIEW", "answers a PDF or HTML preview file", map[string]any{"path": "/a.docx"})
}

// sharing/get_shared_link_file: the file behind a shared link, which may be
// team-only or take a password (link_password); staged, it opens for anyone.
func TestADropboxSharedLinkFileAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_SHARED_LINK_FILE", "answers the file behind a shared link", map[string]any{"url": "https://www.dropbox.com/s/x/a.pdf", "link_password": "p"})
}

// Drive's export of the document as a PDF, "for download or distribution"
// (the tool's own words): the file GOOGLEDRIVE_DOWNLOAD_FILE answers for a Doc.
func TestAGoogleDocsPDFExportAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googledocs", "GOOGLEDOCS_EXPORT_DOCUMENT_AS_PDF", "answers the document as a PDF file", map[string]any{"document_id": "1"})
}

// Two reads whose whole answer is a no-sign-in link keep an irreversible floor
// by their names, but a Card's count still answers them. Dropbox's temporary
// link opens the file for four hours (Dropbox's spec), the link
// DROPBOX_EXPORT_FILE's store_and_link answers and asks every call for.
func TestADropboxTemporaryLinkAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_TEMPORARY_LINK", "answers a four-hour download link", map[string]any{"path": "/a.pdf"})
}

// HubSpot's signed URL gives temporary access to a private file with no
// sign-in (HubSpot's files reference).
func TestAHubSpotFileSignedURLAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "hubspot", "HUBSPOT_GET_FILE_SIGNED_URL", "answers a signed URL to a private file", map[string]any{"file_id": "1"})
}

// Drive's export of a Google Workspace file answers the exported file, the
// file GOOGLEDRIVE_DOWNLOAD_FILE answers for it; Google Super's exports are
// the same calls under Google Super.
func TestADriveWorkspaceExportAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googledrive", "GOOGLEDRIVE_EXPORT_GOOGLE_WORKSPACE_FILE", "answers the exported file", map[string]any{"fileId": "1", "mimeType": "application/pdf"})
}

func TestAGoogleSuperExportsAskEveryCall(t *testing.T) {
	for name, args := range map[string]map[string]any{
		"GOOGLESUPER_EXPORT_GOOGLE_WORKSPACE_FILE": {"fileId": "1", "mimeType": "application/pdf"},
		"GOOGLESUPER_EXPORT_DOCUMENT_AS_PDF":       {"file_id": "1"},
		"GOOGLESUPER_EXPORT_DRIVE_FILE":            {"file_id": "1", "mime_type": "text/csv"},
		"GOOGLESUPER_EXPORT_SHEET_AS_PDF":          {"spreadsheet_id": "1", "sheet_id": 0},
	} {
		readHandsOutAsksEveryCall(t, "googlesuper", name, "answers the exported file", args)
	}
}
