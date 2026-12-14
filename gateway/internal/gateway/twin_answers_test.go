package gateway

import "testing"

// Batch 67: reads that answer what a held twin answers: a staged file, an
// OAuth link, a token or a download link. Each should ask every call at an
// irreversible floor, read-only or not, as its twin does.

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
