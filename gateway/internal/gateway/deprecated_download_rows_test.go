package gateway

import "testing"

// Deprecated tools are still served, so a Card can still name them. Each of
// these answers what its held twin answers (a staged file behind a presigned
// link, or a page thumbnail URL anyone holding it opens), and asks every call
// at an irreversible floor, read-only or not, as its twin does.
func TestEachDeprecatedOrRenditionDownloadAsksLikeItsTwin(t *testing.T) {
	for _, c := range []struct {
		app, name, twin string
		args            map[string]any
	}{
		{"googledrive", "GOOGLEDRIVE_PARSE_FILE", "GOOGLEDRIVE_DOWNLOAD_FILE", map[string]any{"file_id": "f", "mime_type": "application/pdf"}},
		{"googledrive", "GOOGLEDRIVE_DOWNLOAD_FILE2", "GOOGLEDRIVE_DOWNLOAD_FILE_OPERATION", map[string]any{"file_id": "f"}},
		{"googlesuper", "GOOGLESUPER_PARSE_FILE", "GOOGLESUPER_DOWNLOAD_FILE", map[string]any{"file_id": "f"}},
		{"googlesuper", "GOOGLESUPER_DOWNLOAD_FILE2", "GOOGLESUPER_DOWNLOAD_FILE_OPERATION", map[string]any{"file_id": "f"}},
		{"googlesuper", "GOOGLESUPER_PRESENTATIONS_PAGES_GET_THUMBNAIL", "GOOGLESUPER_GET_PAGE_THUMBNAIL2", map[string]any{"presentationId": "p", "pageObjectId": "g"}},
		{"salesforce", "SALESFORCE_DOWNLOAD_FILE_RENDITION", "SALESFORCE_DOWNLOAD_ATTACHMENT_BODY", map[string]any{"file_id": "f", "rendition_type": "PDF"}},
	} {
		for _, name := range []string{c.twin, c.name} {
			row, ok := tableEntry(c.app, name)
			if !ok || row.class != ClassIrreversible || row.handsOut != HandsOutLink {
				t.Errorf("%s %s: want a reviewed irreversible row that hands out a link, got %v (found %v)", c.app, name, row, ok)
			}
			readHandsOutAsksEveryCall(t, c.app, name, "answers a link anyone holding it opens", c.args)
		}
	}
}
