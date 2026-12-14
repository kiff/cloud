package gateway

import "testing"

// Each of these answers what its held twin answers: a file the connection
// service stages behind a presigned link that opens with no sign-in (the
// staged-file rule), a redirect URL that does the same, a sharing URL's
// driveItem with its no-sign-in downloadUrl, an OAuth link that connects
// someone else's Stripe as the team's, or a storefront token. So each has its
// own reviewed irreversible hands_out row of its twin's kind, and asks every
// call at an irreversible floor, read-only or not, as its twin does.
func TestEachStagedFileAnswerAsksLikeItsTwin(t *testing.T) {
	for _, c := range []struct {
		app, name, twinApp, twin, handsOut string
	}{
		{"gmail", "GMAIL_GET_ATTACHMENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"googlesuper", "GOOGLESUPER_GET_ATTACHMENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"zendesk", "ZENDESK_DOWNLOAD_CUSTOM_OBJECT_RECORD_ATTACHMENT", "zendesk", "ZENDESK_DOWNLOAD_ATTACHMENT", HandsOutLink},
		{"googlephotos", "GOOGLEPHOTOS_GET_MEDIA_ITEM_DOWNLOAD", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"googlesuper", "GOOGLESUPER_GET_MEDIA_ITEM_DOWNLOAD", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_DRIVE_ITEM", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_SHARED_DRIVE_ITEM", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_CHANNEL_MESSAGE_HOSTED_CONTENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_DOWNLOAD_CHAT_MESSAGE_HOSTED_CONTENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_MEETING_RECORDING_CONTENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"outlook", "OUTLOOK_DOWNLOAD_OUTLOOK_ATTACHMENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"outlook", "OUTLOOK_DOWNLOAD_GROUP_POST_ATTACHMENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"outlook", "OUTLOOK_DOWNLOAD_PROFILE_PHOTO", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"stripe", "STRIPE_DOWNLOAD_FILE_CONTENTS", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"stripe", "STRIPE_DOWNLOAD_QUOTE_PDF", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"sevdesk", "SEVDESK_DOWNLOAD_INVOICE_PDF", "sevdesk", "SEVDESK_RENDER_INVOICE", HandsOutLink},
		{"wrike", "WRIKE_GET_ATTACHMENTS_DOWNLOAD", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"salesforce", "SALESFORCE_GET_FILE_CONTENT", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"github", "GITHUB_ACTIONS_DOWNLOAD_STEP_LOGS_FOR_WORKFLOW_RUN_JOB", "github", "GITHUB_DOWNLOAD_JOB_LOGS_FOR_A_WORKFLOW_RUN", HandsOutLink},
		{"github", "GITHUB_ACTIONS_DOWNLOAD_WORKFLOW_RUN_ATTEMPT_LOGS", "github", "GITHUB_DOWNLOAD_WORKFLOW_RUN_ATTEMPT_LOGS", HandsOutLink},
		{"github", "GITHUB_GET_RAW_REPOSITORY_CONTENT", "github", "GITHUB_GET_REPOSITORY_CONTENT", HandsOutLink},
		{"outlook", "OUTLOOK_GET_ME_CONTACT_PHOTO", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_MY_PROFILE_PHOTO", "one-drive", "ONE_DRIVE_DOWNLOAD_FILE", HandsOutLink},
		{"zoho-books", "ZOHO_BOOKS_GET_DOCUMENT", "zoho-books", "ZOHO_BOOKS_GET_BILL_ATTACHMENT", HandsOutLink},
		{"zoho-books", "ZOHO_BOOKS_GET_EXPENSE_RECEIPT", "zoho-books", "ZOHO_BOOKS_GET_SALES_ORDER_ATTACHMENT", HandsOutLink},
		{"cal", "CAL_GET_STRIPE_CONNECT_INFO", "cal", "CAL_GET_STRIPE_CONNECT_URL", HandsOutLink},
		{"shopify", "SHOPIFY_RETRIEVES_LIST_STOREFRONT_ACCESS_TOKENS_THAT_HAVE", "shopify", "SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS", HandsOutCredential},
		{"microsoft-teams", "MICROSOFT_TEAMS_GET_SHARED_DRIVE_ITEM", "one-drive", "ONE_DRIVE_GET_SHARE", HandsOutLink},
	} {
		for _, at := range []struct{ app, name string }{{c.twinApp, c.twin}, {c.app, c.name}} {
			row, ok := tableEntry(at.app, at.name)
			if !ok || row.class != ClassIrreversible || row.handsOut != c.handsOut {
				t.Errorf("%s %s: want a reviewed irreversible row that hands out a %s, got %v (found %v)", at.app, at.name, c.handsOut, row, ok)
			}
		}
		readHandsOutAsksEveryCall(t, c.app, c.name, "answers what its held twin answers", map[string]any{})
	}
}
