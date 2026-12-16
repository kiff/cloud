package gateway

import "testing"

// Batch 90: calls that let a person, team or role into what's shared, or raise what they may do
// there. Each floors at irreversible, as the same app's adding call already does: once someone
// is in, what they read or did there can't be taken back by taking them out.

// Dropbox: a member's access level on a file or shared folder raised (viewer to editor or owner),
// as DROPBOX_ADD_FILE_MEMBER and DROPBOX_ADD_FOLDER_MEMBER_ACTION let one in.
func TestADropboxFileMembersAccessRaisedLetsThemIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_UPDATE_FILE_MEMBER", "updates a file member's access level")
}

func TestADropboxFolderMembersAccessRaisedLetsThemIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_UPDATE_FOLDER_MEMBER", "updates a folder member's access level")
}

// Dropbox team groups: members added to a group get every folder the group is in, as
// DROPBOX_ADD_TEAM_MEMBERS lets a member into the team; a group member made its owner manages it.
func TestDropboxTeamGroupMembersAddedAreLetIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_ADD_TEAM_GROUP_MEMBERS", "adds members to a team group")
}

func TestADropboxGroupMemberMadeOwnerIsRaised(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_UPDATE_GROUP_MEMBER_ACCESS_TYPE", "sets a group member's access type")
}

// GitHub: an organization role given to a team, as GITHUB_ASSIGN_ORGANIZATION_ROLE_TO_USER gives
// it to a user; a team's permission on a project, as on a repository
// (GITHUB_ADD_OR_UPDATE_TEAM_REPOSITORY_PERMISSIONS).
func TestAGitHubOrganizationRoleGivenToATeamRaisesIt(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ASSIGN_ORGANIZATION_ROLE_TO_TEAM", "assigns an organization role to a team")
}

func TestAGitHubTeamsProjectPermissionLetsItIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_OR_UPDATE_TEAM_PROJECT_PERMISSIONS", "adds or updates a team's project permissions")
}

// Discord: a channel's permission overwrite allows a role or member to see and post there; a
// role's permissions raised reach everyone holding it, as DISCORDBOT_ADD_GUILD_MEMBER_ROLE does
// for one member.
func TestADiscordChannelPermissionOverwriteLetsThemIn(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_SET_CHANNEL_PERMISSION_OVERWRITE", "modifies channel permissions")
}

func TestADiscordRolesPermissionsRaisedReachEveryHolder(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_UPDATE_GUILD_ROLE", "modifies a guild role")
}

// Cal.com: a membership's role changed (member to admin or owner), as
// CAL_CREATE_MEMBERSHIP_FOR_ORGANIZATION and CAL_CREATE_TEAM_MEMBERSHIP_WITH_ROLE set one.
func TestACalOrganizationMembershipsRoleRaised(t *testing.T) {
	sharedAccessFloors(t, "cal", "CAL_MODIFY_ORGANIZATION_MEMBERSHIP_BY_ID", "modifies an organization membership")
}

func TestACalTeamMembershipsRoleRaised(t *testing.T) {
	sharedAccessFloors(t, "cal", "CAL_UPDATE_TEAM_MEMBERSHIP_BY_ID", "updates a team membership")
}

// Excel: a workbook's permission given to recipients, the same Graph invite on the drive item
// that ONE_DRIVE_INVITE_USER_TO_ITEM makes.
func TestAnExcelWorkbookPermissionLetsRecipientsIn(t *testing.T) {
	sharedAccessFloors(t, "excel", "EXCEL_ADD_WORKBOOK_PERMISSION", "adds a workbook permission")
}

// Dynamics 365: a security role given to a user raises what they may read and change.
func TestADynamicsSecurityRoleGivenRaisesTheUser(t *testing.T) {
	sharedAccessFloors(t, "dynamics365", "DYNAMICS365_ASSIGN_USER_SECURITY_ROLE", "assigns a security role to a user")
}
