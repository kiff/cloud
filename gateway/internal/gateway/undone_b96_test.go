package gateway

import "testing"

// Batch 96: reads whose answer opens something past the account, or adds
// the account to something, which the rules class a plain read. Each needs a
// reviewed row, so it asks every call at an irreversible floor. Every test
// fails until its row is in.

// GitHub: the starred gist list answers each starred gist, secret ones
// included, with its html_url and each file's raw_url. On a secret gist those
// open it with no sign-in to whoever holds them (GitHub's docs on secret
// gists), as the signed-in gist list does by its reviewed row. A read on a
// test account answered a starred secret gist with its raw_url.
func TestTheStarredGistListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_LIST_STARRED_GISTS", "lists starred gists, secret ones too, with their links", map[string]any{"per_page": 100})
}

// Jira: the attachment read answers the attachment's file (its binary
// content, saved under the file_name it takes), and the connection service
// stages every file a tool returns behind a presigned URL that opens it with
// no sign-in, as Confluence's attachment download does by its reviewed row.
func TestAJiraAttachmentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "jira", "JIRA_GET_ATTACHMENT", "downloads an issue's attachment", map[string]any{"attachment_id": "10001", "file_name": "a.pdf"})
}

// Salesforce: an image in a rich text field and an Enhanced Note's Content
// blob are downloaded as files, the same blob reads as the legacy Attachment
// Body download, which hands out a presigned link by its reviewed row.
func TestASalesforceRichTextImageReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "salesforce", "SALESFORCE_GET_RICH_TEXT_IMAGE", "downloads an image from a rich text field", map[string]any{"sobject": "Account", "record_id": "001000000000001", "field_name": "Notes__c", "content_reference_id": "0EM5e0000000001"})
}

func TestASalesforceEnhancedNoteContentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "salesforce", "SALESFORCE_GET_ENHANCED_NOTE_CONTENT", "downloads an Enhanced Note's content", map[string]any{"content_note_id": "069000000000001"})
}

// OneDrive: resolving a sharing URL takes prefer_redeem, and with
// redeemSharingLink Microsoft Graph grants the caller durable access to the
// item, "equivalent to the caller navigating to the sharing link in the
// browser (accepting the sharing gesture)" (shares-get). That adds the
// account to the item for good: never a read, whatever the app marks.
//
// A redeem whose select leaves the download link out still lets the account
// in, so it's checked here too: there the link rule holds nothing, and the
// reviewed row alone keeps the floor.
func TestAOneDriveSharingLinkResolveCanLetTheAccountIn(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_GET_DRIVE_ITEM_BY_SHARING_URL", "resolves a sharing link, and can redeem it for durable access")
	redeem := map[string]any{"sharing_url": "https://1drv.ms/x", "prefer_redeem": "redeemSharingLink", "select_fields": "id,name"}
	for _, readOnly := range []bool{false, true} {
		tool := realTool{"one-drive", "ONE_DRIVE_GET_DRIVE_ITEM_BY_SHARING_URL", "resolves a sharing link, and can redeem it for durable access"}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(redeem)
		if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || tool.PersonMaySayRead(class, by) {
			t.Errorf("a redeem that leaves the link out (readOnly %v): class %v by %q, floor %v (want irreversible), may say read %v", readOnly, class, by, floor, tool.PersonMaySayRead(class, by))
		}
	}
}
