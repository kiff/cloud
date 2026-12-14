package gateway

import "testing"

// Each of these answers a file, which the connection service stages and
// answers as a presigned link that opens with no sign-in, or answers a
// no-sign-in link itself. Each asks every call at an irreversible floor,
// read-only or not, as its held twin does, and its own reviewed row says so.
func TestEachFileOrLinkAnswerAsksLikeItsTwin(t *testing.T) {
	for _, c := range []struct {
		app, name, twin string
		args            map[string]any
	}{
		{"dropbox", "DROPBOX_READ_FILE", "DROPBOX_DOWNLOAD_ZIP", map[string]any{"path": "/a.pdf"}},
		{"dropbox", "DROPBOX_GET_THUMBNAIL", "DROPBOX_DOWNLOAD_ZIP", map[string]any{"path": "/a.jpg"}},
		{"dropbox", "DROPBOX_GET_THUMBNAIL_V2", "DROPBOX_DOWNLOAD_ZIP", map[string]any{"resource_type": "path", "path": "/a.jpg"}},
		{"dropbox", "DROPBOX_GET_FILE_PREVIEW", "DROPBOX_DOWNLOAD_ZIP", map[string]any{"path": "/a.docx"}},
		{"dropbox", "DROPBOX_GET_SHARED_LINK_FILE", "DROPBOX_DOWNLOAD_ZIP", map[string]any{"url": "https://www.dropbox.com/s/x/a.pdf"}},
		{"dropbox", "DROPBOX_GET_TEMPORARY_LINK", "DROPBOX_EXPORT_FILE", map[string]any{"path": "/a.pdf"}},
		{"googledocs", "GOOGLEDOCS_EXPORT_DOCUMENT_AS_PDF", "", map[string]any{"document_id": "d"}},
		{"googledrive", "GOOGLEDRIVE_EXPORT_GOOGLE_WORKSPACE_FILE", "GOOGLEDRIVE_DOWNLOAD_FILE", map[string]any{"fileId": "f", "mimeType": "application/pdf"}},
		{"googlesuper", "GOOGLESUPER_EXPORT_GOOGLE_WORKSPACE_FILE", "GOOGLESUPER_DOWNLOAD_FILE", map[string]any{"fileId": "f", "mimeType": "application/pdf"}},
		{"googlesuper", "GOOGLESUPER_EXPORT_DOCUMENT_AS_PDF", "GOOGLESUPER_DOWNLOAD_FILE", map[string]any{"file_id": "f"}},
		{"googlesuper", "GOOGLESUPER_EXPORT_DRIVE_FILE", "GOOGLESUPER_DOWNLOAD_FILE", map[string]any{"file_id": "f", "mime_type": "text/csv"}},
		{"googlesuper", "GOOGLESUPER_EXPORT_SHEET_AS_PDF", "GOOGLESUPER_DOWNLOAD_FILE", map[string]any{"spreadsheet_id": "s", "sheet_id": 0}},
		{"hubspot", "HUBSPOT_GET_FILE_SIGNED_URL", "HUBSPOT_DOWNLOAD_CMS_SOURCE_FILE", map[string]any{"file_id": "f"}},
	} {
		names := []string{c.name}
		if c.twin != "" {
			names = append([]string{c.twin}, c.name)
		} else {
			// Google Docs has no download of its own: its twin is Drive's.
			if row, ok := tableEntry("googledrive", "GOOGLEDRIVE_DOWNLOAD_FILE"); !ok || row.handsOut != HandsOutLink {
				t.Errorf("googledrive GOOGLEDRIVE_DOWNLOAD_FILE: the Docs export's twin lost its row (%v, %v)", row, ok)
			}
		}
		for _, name := range names {
			row, ok := tableEntry(c.app, name)
			if !ok || row.class != ClassIrreversible || row.handsOut != HandsOutLink {
				t.Errorf("%s %s: want a reviewed irreversible row that hands out a link, got %v (found %v)", c.app, name, row, ok)
			}
			readHandsOutAsksEveryCall(t, c.app, name, "answers a file or a link anyone holding it opens", c.args)
		}
	}
}
