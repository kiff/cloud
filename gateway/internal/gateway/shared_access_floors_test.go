package gateway

import "testing"

// sharedAccessFloors says a call that hands someone outside the account access to a file, by a
// link that opens it or by a permission granted to an address, a domain or anyone, is approved
// at the irreversible floor, at either ReadOnly value, and that no "It only reads" lowers it. A
// Card that signs "write" would otherwise share files with no ask. KIFF's own twins hold the
// same effect there: Dropbox's create_shared_link (an access name) and Slack's public sharing
// of a file (a reviewed row, asked each call).
func sharedAccessFloors(t *testing.T, app, name, does string) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(map[string]any{})
		if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || tool.PersonMaySayRead(class, by) {
			t.Errorf("%s (readOnly %v): class %v by %q, floor %v (want irreversible), may say read %v", name, readOnly, class, by, floor, tool.PersonMaySayRead(class, by))
		}
	}
}

// Dropbox's sharing/create_shared_link, deprecated but still listed: it makes and answers a
// link to a file or folder, public by default. The `_simple` tail keeps the name off the access
// rule its twin DROPBOX_CREATE_SHARED_LINK meets.
func TestADropboxSimpleSharedLinkHandsOutAccess(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_CREATE_SHARED_LINK_SIMPLE", "creates a shared link")
}

// sharing/modify_shared_link_settings: requested_visibility public opens an existing link to
// anyone, and remove_expiration keeps it open.
func TestADropboxSharedLinkSettingsCanOpenALinkToAnyone(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_MODIFY_SHARED_LINK_SETTINGS", "modifies a shared link's settings")
}

// Drive's permissions.create: type anyone, domain or user, any role up to writer, and an email
// to the person by default.
func TestAGoogleDrivePermissionSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "googledrive", "GOOGLEDRIVE_CREATE_PERMISSION", "shares a file")
}

// The same, for many files or people at once.
func TestAGoogleDrivePermissionsBatchSharesFiles(t *testing.T) {
	sharedAccessFloors(t, "googledrive", "GOOGLEDRIVE_CREATE_PERMISSIONS_BATCH", "shares files")
}

// The deprecated permissions.create, still listed: user, group, domain or anyone, and
// transfer_ownership.
func TestAGoogleDriveSharingPreferenceSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "googledrive", "GOOGLEDRIVE_ADD_FILE_SHARING_PREFERENCE", "shares a file")
}

// permissions.update: raises a role up to writer, or hands the file over with
// transferOwnership.
func TestAGoogleDrivePermissionUpdateRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "googledrive", "GOOGLEDRIVE_UPDATE_PERMISSION", "changes who may do what with a file")
}

// The same Drive API under googlesuper.
func TestAGoogleSuperPermissionSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "googlesuper", "GOOGLESUPER_CREATE_PERMISSION", "shares a file")
}

func TestAGoogleSuperSharingPreferenceSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "googlesuper", "GOOGLESUPER_ADD_FILE_SHARING_PREFERENCE", "shares a file")
}

// Microsoft Graph's driveItem invite: grants read or write to the addresses given and, with
// sendInvitation, mails them.
func TestAOneDriveItemPermissionSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_CREATE_ITEM_PERMISSION", "shares a file")
}

// Graph's shares/{id}/permission/grant: gives the people named access through a sharing link.
func TestAOneDriveShareGrantSharesAFile(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_GRANT_SHARE_PERMISSION", "grants access through a sharing link")
}

// The twins already held at the irreversible floor pass the same helper.
func TestSharedAccessFloorsPassOnTheHeldTwins(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_CREATE_SHARED_LINK", "creates a shared link")
	sharedAccessFloors(t, "slack", "SLACK_ENABLE_PUBLIC_SHARING_OF_A_FILE", "makes a file public")
}
