package gateway

import "testing"

// Google Drive's deprecated "Export or download a file" exports a Workspace
// file or downloads any other (the tool's own description): the file the
// connection service hands out as a presigned link, as GOOGLEDRIVE_DOWNLOAD_FILE
// does, whose row asks every call. With no row it's unknown: a Card's count
// answers it, and read-only the person may say it only reads.
func TestADriveParseFileAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googledrive", "GOOGLEDRIVE_PARSE_FILE", "answers the file as a presigned link",
		map[string]any{"file_id": "f"})
}

// Google Drive's deprecated long-running download, the twin of
// GOOGLEDRIVE_DOWNLOAD_FILE_OPERATION, whose row asks every call.
func TestADriveDownloadFile2AsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googledrive", "GOOGLEDRIVE_DOWNLOAD_FILE2", "answers the file as a presigned link",
		map[string]any{"file_id": "f"})
}

// The same two under Google Super.
func TestAGoogleSuperParseFileAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesuper", "GOOGLESUPER_PARSE_FILE", "answers the file as a presigned link",
		map[string]any{"file_id": "f"})
}

func TestAGoogleSuperDownloadFile2AsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesuper", "GOOGLESUPER_DOWNLOAD_FILE2", "answers the file as a presigned link",
		map[string]any{"file_id": "f"})
}

// Google Super's deprecated page thumbnail returns "a thumbnail image URL"
// (the tool's own description), the same no-sign-in contentUrl
// GOOGLESUPER_GET_PAGE_THUMBNAIL2 answers, whose row asks every call.
func TestAGoogleSuperDeprecatedPageThumbnailAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesuper", "GOOGLESUPER_PRESENTATIONS_PAGES_GET_THUMBNAIL", "answers a no-sign-in thumbnail link",
		map[string]any{"presentationId": "p", "pageObjectId": "g"})
}

// Salesforce's file rendition downloads "a binary rendition of a Salesforce
// file, such as a PDF or thumbnail" (the tool's own description): a file the
// connection service hands out as a presigned link, as
// SALESFORCE_DOWNLOAD_ATTACHMENT_BODY does, whose row asks every call.
func TestASalesforceFileRenditionAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "salesforce", "SALESFORCE_DOWNLOAD_FILE_RENDITION", "answers the rendition as a presigned link",
		map[string]any{"file_id": "f"})
}
