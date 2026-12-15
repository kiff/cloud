package gateway

import "testing"

// Batch 108: Microsoft Graph's list of a driveItem's permissions answers each
// sharing link's webUrl to a caller who can create sharing permissions (the
// owner of the item), and an anonymous link opens the item for anyone holding
// it, with no sign-in. The tool takes no argument that leaves the link out.
func TestAOneDriveItemPermissionsAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "one-drive", "ONE_DRIVE_GET_ITEM_PERMISSIONS", "answers each sharing link's URL, which an anonymous link opens with no sign-in", map[string]any{"item_id": "01ABC"})
}
