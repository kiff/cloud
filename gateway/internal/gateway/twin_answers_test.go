package gateway

import "testing"

// Batch 67: reads that answer what a held twin answers, and Microsoft's
// permission lists, which answer each sharing link's webUrl. Each should ask
// every call at an irreversible floor, read-only or not, as its twin does.

// The same staged file as OUTLOOK_DOWNLOAD_PROFILE_PHOTO: the photo "as a file".
func TestATeamsProfilePhotoDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_GET_MY_PROFILE_PHOTO", "downloads the signed-in user's profile photo as a file", map[string]any{})
}

// "Download an accounting document directly": a staged file, as
// ZOHO_BOOKS_GET_INVOICE_ATTACHMENT's download is.
func TestAZohoBooksDocumentDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoho-books", "ZOHO_BOOKS_GET_DOCUMENT", "downloads an accounting document", map[string]any{"document_id": "1"})
}

// "Download the receipt attached to an expense": the twin of the bill and
// sales order attachment reads.
func TestAZohoBooksExpenseReceiptDownloadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "zoho-books", "ZOHO_BOOKS_GET_EXPENSE_RECEIPT", "downloads an expense's receipt", map[string]any{"expense_id": "1"})
}

// The same Stripe Connect authorization URL as CAL_GET_STRIPE_CONNECT_URL:
// whoever completes it connects their Stripe account as the user's.
func TestACalStripeConnectInfoReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "cal", "CAL_GET_STRIPE_CONNECT_INFO", "answers a Stripe Connect authorization URL", map[string]any{})
}

// A file request's url takes uploads into the person's Dropbox from anyone,
// "whether they have a Dropbox account or not" (Dropbox's help on file
// requests), as a Teams upload session's uploadUrl does.
func TestADropboxFileRequestReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_GET_FILE_REQUEST", "answers a file request with its upload url", map[string]any{"id": "x"})
}

func TestADropboxFileRequestListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_LIST_FILE_REQUESTS", "lists file requests with their upload urls", map[string]any{})
}

func TestADropboxFileRequestListContinueAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "dropbox", "DROPBOX_LIST_FILE_REQUESTS_CONTINUE", "lists more file requests with their upload urls", map[string]any{"cursor": "x"})
}

// The storefront tokens themselves, as SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS'
// credential row says: the same endpoint, "The issued public access token".
func TestAShopifyStorefrontTokenListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "shopify", "SHOPIFY_RETRIEVES_LIST_STOREFRONT_ACCESS_TOKENS_THAT_HAVE", "lists the shop's storefront access tokens", map[string]any{})
}

// A sharing URL resolved to its driveItem, whose @microsoft.graph.downloadUrl
// opens the content with no sign-in, as ONE_DRIVE_GET_SHARE's row says.
func TestATeamsSharedDriveItemReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_GET_SHARED_DRIVE_ITEM", "resolves a sharing URL to its drive item", map[string]any{"sharing_url": "https://contoso.sharepoint.com/x"})
}

// Graph's permission list answers each sharing link's webUrl, and an
// anonymous one is "usable by anyone ... without needing to sign in"
// (Graph's sharingLink reference).
func TestAOneDriveItemPermissionListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "one-drive", "ONE_DRIVE_GET_ITEM_PERMISSIONS", "lists an item's permissions with their sharing links", map[string]any{"item_id": "x"})
}

func TestATeamsDriveItemPermissionListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "microsoft-teams", "MICROSOFT_TEAMS_LIST_DRIVE_ITEM_PERMISSIONS", "lists a drive item's sharing permissions", map[string]any{"item_id": "x"})
}

func TestAnExcelWorkbookPermissionListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "excel", "EXCEL_LIST_WORKBOOK_PERMISSIONS", "lists which users or links have access to a workbook", map[string]any{"item_id": "x"})
}

func TestASharePointItemPermissionListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "one-drive", "ONE_DRIVE_LIST_SHAREPOINT_ITEM_PERMISSIONS", "lists a SharePoint list item's permissions", map[string]any{"item_id": "x"})
}
