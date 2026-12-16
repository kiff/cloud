package gateway

import "testing"

// OneDrive's thumbnails read answers each thumbnail's url. Microsoft Graph's
// list-thumbnails reference shows the content request answering a 302 to a
// files.1drv.com URL, which the caller then opens with no bearer token:
// whoever holds the url sees the file's image. The download of one thumbnail
// already asks every call; this read classes as a plain read and runs free.
func TestAOneDriveThumbnailsReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "one-drive", "ONE_DRIVE_GET_ITEM_THUMBNAILS", "answers thumbnail URLs", map[string]any{"item_id": "01ABC"})
}

// SharePoint's item permissions list answers each sharing link's webUrl, and
// Graph's permission resource documents a link that "works for anyone, without
// needing to sign in" (scope anonymous). OneDrive's own item permissions list
// asks every call for that reason; the SharePoint list item's runs free.
func TestASharePointItemPermissionsListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "one-drive", "ONE_DRIVE_LIST_SHAREPOINT_ITEM_PERMISSIONS", "lists permissions with their sharing links", map[string]any{"site_id": "contoso.sharepoint.com,1,2", "list_id": "L1", "item_id": "7"})
}

// Box's thumbnail read answers the image itself, which the connection service
// stages and answers as a presigned URL that opens with no sign-in, as for
// every file a tool returns. Box's file download asks every call; its
// thumbnail runs free.
func TestABoxThumbnailReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "box", "BOX_GET_FILE_THUMBNAIL", "answers a thumbnail image", map[string]any{"file_id": "12345", "extension": "png"})
}
