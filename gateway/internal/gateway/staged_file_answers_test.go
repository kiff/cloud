package gateway

import "testing"

// Each of these answers a file: the connection service stages every file a
// tool returns and answers a presigned link to it, which opens with no sign-in
// (the staged-file rule, cloud#629), or answers a redirect URL that does the
// same. So each asks every call at an irreversible floor, like its held twins
// (ONE_DRIVE_DOWNLOAD_FILE, ZENDESK_DOWNLOAD_ATTACHMENT, GITHUB_DOWNLOAD_WORKFLOW_RUN_ATTEMPT_LOGS).

func TestAGmailAttachmentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "gmail", "GMAIL_GET_ATTACHMENT", "returns the attachment as a downloadable file", map[string]any{})
}

func TestAGoogleSuperGmailAttachmentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesuper", "GOOGLESUPER_GET_ATTACHMENT", "returns the attachment as a downloadable file", map[string]any{})
}

func TestAZendeskCustomObjectAttachmentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zendesk", "ZENDESK_DOWNLOAD_CUSTOM_OBJECT_RECORD_ATTACHMENT", "returns the attachment as a downloadable file", map[string]any{})
}

func TestAGooglePhotosMediaDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlephotos", "GOOGLEPHOTOS_GET_MEDIA_ITEM_DOWNLOAD", "returns the media item as a file", map[string]any{})
}

func TestAGoogleSuperPhotosMediaDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "googlesuper", "GOOGLESUPER_GET_MEDIA_ITEM_DOWNLOAD", "returns the media item as a file", map[string]any{})
}

func TestATeamsDriveItemDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_DRIVE_ITEM", "downloads the file's content", map[string]any{})
}

func TestATeamsSharedDriveItemDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_SHARED_DRIVE_ITEM", "downloads the file a share points to", map[string]any{})
}

func TestATeamsChannelHostedContentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_CHANNEL_MESSAGE_HOSTED_CONTENT", "downloads a channel message's hosted content", map[string]any{})
}

func TestATeamsChatHostedContentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_CHAT_MESSAGE_HOSTED_CONTENT", "downloads a chat message's hosted content", map[string]any{})
}

func TestATeamsMeetingRecordingDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_GET_MEETING_RECORDING_CONTENT", "returns the recording as a downloadable file", map[string]any{})
}

func TestAnOutlookAttachmentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "outlook", "OUTLOOK_DOWNLOAD_OUTLOOK_ATTACHMENT", "downloads a mail attachment", map[string]any{})
}

func TestAnOutlookGroupPostAttachmentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "outlook", "OUTLOOK_DOWNLOAD_GROUP_POST_ATTACHMENT", "downloads a group post's attachment", map[string]any{})
}

func TestAnOutlookProfilePhotoDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "outlook", "OUTLOOK_DOWNLOAD_PROFILE_PHOTO", "downloads the profile photo", map[string]any{})
}

func TestAStripeFileContentsDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_DOWNLOAD_FILE_CONTENTS", "downloads a file's contents", map[string]any{})
}

func TestAStripeQuotePDFDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_DOWNLOAD_QUOTE_PDF", "downloads a quote's PDF", map[string]any{})
}

func TestASevdeskInvoicePDFDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "sevdesk", "SEVDESK_DOWNLOAD_INVOICE_PDF", "downloads an invoice PDF", map[string]any{})
}

func TestAWrikeAttachmentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "wrike", "WRIKE_GET_ATTACHMENTS_DOWNLOAD", "downloads an attachment's file", map[string]any{})
}

func TestASalesforceFileContentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "salesforce", "SALESFORCE_GET_FILE_CONTENT", "returns a file's binary content", map[string]any{})
}

func TestAGitHubStepLogsDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_ACTIONS_DOWNLOAD_STEP_LOGS_FOR_WORKFLOW_RUN_JOB", "answers a no-sign-in redirect URL to the logs", map[string]any{})
}

func TestAGitHubRunAttemptLogsDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_ACTIONS_DOWNLOAD_WORKFLOW_RUN_ATTEMPT_LOGS", "answers a no-sign-in redirect URL to the logs", map[string]any{})
}

// Batch 66: the twins of GITHUB_GET_REPOSITORY_CONTENT and
// OUTLOOK_DOWNLOAD_PROFILE_PHOTO that answer the same staged file.

func TestAGitHubRawRepositoryContentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_GET_RAW_REPOSITORY_CONTENT", "fetches raw file content as a downloadable file", map[string]any{})
}

func TestAOutlookContactPhotoDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "outlook", "OUTLOOK_GET_ME_CONTACT_PHOTO", "downloads a contact photo's bytes", map[string]any{})
}
