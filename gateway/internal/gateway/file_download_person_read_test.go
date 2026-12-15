package gateway

import "testing"

// A tool that answers with a file answers with a link: the connection
// service stages every file a tool returns in temporary storage and shares
// it through a presigned URL, valid an hour by default, that opens with no
// sign-in (its data-retention page). So a file download hands out a link,
// as Slack's downloads do by their reviewed rows, and the person can't say
// it only reads: it gets no read floor and asks every call.
func fileDownloadGetsNoPersonRead(t *testing.T, app string, names ...string) {
	t.Helper()
	for _, name := range names {
		tool := realTool{app, name, ""}.managed()
		tool.ReadOnly = true
		c, by := tool.ClassBy()
		if tool.PersonMaySayRead(c, by) {
			t.Errorf("%s (%s by %q): the person may say it only reads, but its answer is a presigned link to the file", name, c, by)
		}
	}
}

func TestABexioFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "bexio", "BEXIO_DOWNLOAD_FILE", "BEXIO_PREVIEW_FILE")
}

func TestABitbucketFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "bitbucket", "BITBUCKET_DOWNLOAD_REPOSITORY_ARCHIVE")
}

func TestAConfluenceFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "confluence", "CONFLUENCE_DOWNLOAD_ATTACHMENT")
}

func TestADropboxFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "dropbox", "DROPBOX_DOWNLOAD_ZIP")
}

func TestAExcelFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "excel", "EXCEL_DOWNLOAD_WORKBOOK")
}

func TestAFigmaFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "figma", "FIGMA_DOWNLOAD_FIGMA_IMAGES")
}

func TestAGitHubFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "github", "GITHUB_DOWNLOAD_AN_ARTIFACT", "GITHUB_DOWNLOAD_A_REPOSITORY_ARCHIVE_TAR", "GITHUB_DOWNLOAD_A_REPOSITORY_ARCHIVE_ZIP", "GITHUB_DOWNLOAD_JOB_LOGS_FOR_A_WORKFLOW_RUN", "GITHUB_DOWNLOAD_WORKFLOW_RUN_ATTEMPT_LOGS", "GITHUB_DOWNLOAD_WORKFLOW_RUN_LOGS")
}

func TestAGoogleDriveFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "googledrive", "GOOGLEDRIVE_DOWNLOAD_FILE", "GOOGLEDRIVE_DOWNLOAD_FILE_OPERATION", "GOOGLEDRIVE_DOWNLOAD_FILE_REVISION")
}

func TestAGoogleSuperFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "googlesuper", "GOOGLESUPER_DOWNLOAD_FILE", "GOOGLESUPER_DOWNLOAD_FILE_OPERATION", "GOOGLESUPER_DOWNLOAD_FILE_REVISION")
}

func TestAHubSpotFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "hubspot", "HUBSPOT_DOWNLOAD_CMS_SOURCE_FILE")
}

func TestALexofficeFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "lexoffice", "LEXOFFICE_DOWNLOAD_FILE")
}

func TestAMoneybirdFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "moneybird", "MONEYBIRD_DOWNLOAD_DOCUMENT_ATTACHMENT")
}

func TestAOneDriveFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", "ONE_DRIVE_DOWNLOAD_FILE_BY_PATH", "ONE_DRIVE_DOWNLOAD_ITEM_AS_FORMAT", "ONE_DRIVE_DOWNLOAD_ITEM_THUMBNAIL", "ONE_DRIVE_DOWNLOAD_ITEM_VERSION", "ONE_DRIVE_DOWNLOAD_THUMBNAIL_BY_PATH")
}

func TestAPipedriveFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "pipedrive", "PIPEDRIVE_DOWNLOAD_FILE")
}

func TestASalesforceFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "salesforce", "SALESFORCE_DOWNLOAD_ATTACHMENT_BODY")
}

func TestASevDeskFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "sevdesk", "SEVDESK_DOWNLOAD_DOCUMENT")
}

func TestASupabaseFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "supabase", "SUPABASE_DOWNLOAD_PRIVATE_OBJECT", "SUPABASE_DOWNLOAD_PUBLIC_OBJECT", "SUPABASE_DOWNLOAD_SIGNED_OBJECT", "SUPABASE_DOWNLOAD_STORAGE_OBJECT", "SUPABASE_RENDER_AUTHENTICATED_IMAGE", "SUPABASE_RENDER_SIGNED_IMAGE")
}

func TestAWhatsAppFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "whatsapp", "WHATSAPP_DOWNLOAD_MEDIA")
}

func TestAYouTubeFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "youtube", "YOUTUBE_LOAD_CAPTIONS")
}

func TestAZendeskFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "zendesk", "ZENDESK_DOWNLOAD_ATTACHMENT")
}

func TestAZohoFileDownloadGetsNoPersonRead(t *testing.T) {
	fileDownloadGetsNoPersonRead(t, "zoho", "ZOHO_DOWNLOAD_RECORD_ATTACHMENT", "ZOHO_DOWNLOAD_RECORD_EMAIL_ATTACHMENT", "ZOHO_DOWNLOAD_RECORD_PHOTO")
}
