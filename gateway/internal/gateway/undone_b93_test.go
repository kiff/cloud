package gateway

import "testing"

// Batch 93: calls that give someone access, or more access, and that class irreversible but
// floor at write, so a Card signed at write runs them with no ask. Their twins already floor
// (shared_access_floors_test.go, access_*_test.go).

// Drive v2's permissions.patch: raises a role up to writer or owner, turns on withLink, or hands
// the file over with transferOwnership. Its v3 twin GOOGLEDRIVE_UPDATE_PERMISSION floors.
func TestAGoogleDrivePermissionPatchRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "googledrive", "GOOGLEDRIVE_PATCH_PERMISSION", "changes who may do what with a file")
}

// The same Drive calls under googlesuper.
func TestAGoogleSuperPermissionPatchRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "googlesuper", "GOOGLESUPER_PATCH_PERMISSION", "changes who may do what with a file")
}

func TestAGoogleSuperPermissionUpdateRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "googlesuper", "GOOGLESUPER_UPDATE_PERMISSION", "changes who may do what with a file")
}

// permissions.create for many files or people at once; GOOGLEDRIVE_CREATE_PERMISSIONS_BATCH floors.
func TestAGoogleSuperPermissionsBatchSharesFiles(t *testing.T) {
	sharedAccessFloors(t, "googlesuper", "GOOGLESUPER_CREATE_PERMISSIONS_BATCH", "shares files")
}

// Graph's PATCH on a drive item's permission: roles read to write, on a person's grant or a link,
// and it answers the permission, a link's no-sign-in URL included.
func TestAOneDrivePermissionUpdateRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_UPDATE_DRIVE_ITEMS_PERMISSIONS", "changes who may do what with a file")
}

// Salesforce's analytics folder shares: a report or dashboard folder shared with users, groups,
// roles or the whole organization, at view, edit or manage.
func TestASalesforceFolderShareLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_CREATE_FOLDER_SHARES", "shares a folder")
}

func TestASalesforceFolderSharesReplaceLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_REPLACE_FOLDER_SHARES", "replaces who a folder is shared with")
}

func TestASalesforceFolderShareUpdateRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_UPDATE_FOLDER_SHARE", "changes a folder share's access")
}

// Jira: users or groups added to a project role get every permission the scheme gives that role.
func TestAJiraProjectRoleAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "jira", "JIRA_ADD_USERS_TO_PROJECT_ROLE", "adds users to a project role")
}

// ClickUp: a guest gets a list or task at read, comment, edit or create.
func TestAClickUpGuestOnAListIsLetIn(t *testing.T) {
	sharedAccessFloors(t, "clickup", "CLICKUP_ADD_GUEST_TO_LIST", "gives a guest a list")
}

func TestAClickUpGuestOnATaskIsLetIn(t *testing.T) {
	sharedAccessFloors(t, "clickup", "CLICKUP_ADD_GUEST_TO_TASK", "gives a guest a task")
}

// Trello: a board made public, a person invited by email, a member made admin, a workspace
// invite, a workspace made public.
func TestATrelloBoardMadePublicLetsAnyoneIn(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_BOARDS_PREFS_PERMISSION_LEVEL_BY_ID_BOARD", "sets who can see a board")
}

func TestATrelloBoardInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_BOARDS_MEMBERS_BY_ID_BOARD", "invites someone to a board")
}

func TestATrelloBoardMemberTypeRaisesAccess(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_BOARDS_MEMBERS_BY_ID_BOARD_BY_ID_MEMBER", "changes a board member's type")
}

func TestATrelloWorkspaceInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_ORGANIZATIONS_MEMBERS_BY_ID_ORG", "invites someone to a workspace")
}

func TestATrelloWorkspaceMadePublicLetsAnyoneIn(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_ORGANIZATIONS_PREFS_PERMISSION_LEVEL_BY_ID_ORG", "sets who can see a workspace")
}

// WhatsApp: a pre-verified number shared with another business, which can then claim it with no
// code, and the share can't be undone.
func TestAWhatsAppNumberSharedWithAPartnerLetsThemIn(t *testing.T) {
	sharedAccessFloors(t, "whatsapp", "WHATSAPP_SHARE_PREVERIFIED_NUMBERS", "shares a pre-verified number with a partner business")
}
