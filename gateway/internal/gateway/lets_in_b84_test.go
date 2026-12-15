package gateway

import "testing"

// Batch 84: calls that let a person into a file, folder, workspace, team, guild, group, channel or
// chat. Each floors at irreversible, as its reviewed twins do (does: lets_in): ONE_DRIVE_CREATE_ITEM_PERMISSION
// and ONE_DRIVE_GRANT_SHARE_PERMISSION, CLICKUP_INVITE_GUEST_TO_WORKSPACE, DISCORDBOT_ADD_GUILD_MEMBER_ROLE,
// DROPBOX_ADD_TEAM_MEMBERS and GOOGLEDRIVE_CREATE_PERMISSION, CAL_CREATE_MEMBERSHIP_FOR_ORGANIZATION, and
// SLACK_INVITE_USER_TO_CHANNEL and SLACK_UPDATE_USER_GROUP_MEMBERS. Once in, the person reads what's there,
// and an edit can't take back what they've read.

// POST /drives/{id}/items/{id}/invite: grants the recipients a role on the item and can email them.
func TestAOneDriveItemInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_INVITE_USER_TO_ITEM", "invites people to a drive item")
}

// A SharePoint list item's permission granted to a user or group, with its roles.
func TestASharePointItemPermissionGrantLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_GRANT_SHAREPOINT_ITEM_PERMISSION", "grants a SharePoint item permission")
}

// A SharePoint item permission's roles changed: read can become write or owner.
func TestASharePointItemPermissionUpdateWidensWhoMayWrite(t *testing.T) {
	sharedAccessFloors(t, "one-drive", "ONE_DRIVE_UPDATE_SHAREPOINT_ITEM_PERMISSION", "changes a SharePoint item permission's roles")
}

// Invites an email address into the workspace as a member, or as an admin.
func TestAClickUpWorkspaceInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "clickup", "CLICKUP_INVITE_USER_TO_WORKSPACE", "invites a person to the workspace")
}

// PUT /guilds/{guild}/members/{user}: adds a user to the guild, with roles if given.
func TestADiscordGuildMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_ADD_GUILD_MEMBER", "adds a user to a guild")
}

// sharing/add_file_member and sharing/add_folder_member: share a file or shared folder with
// people, by email address included.
func TestADropboxFileMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_ADD_FILE_MEMBER", "shares a file with people")
}

func TestADropboxFolderMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_ADD_FOLDER_MEMBER_ACTION", "shares a folder with people")
}

// Adds a user to an organization's team, with a role up to owner.
func TestACalTeamMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "cal", "CAL_ADD_MEMBER_TO_TEAM_USING_ORG_AND_TEAM_ID", "adds a member to a team")
}

func TestACalTeamMembershipWithRoleLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "cal", "CAL_CREATE_TEAM_MEMBERSHIP_WITH_ROLE", "adds a member to a team with a role")
}

// Adds a member (or an owner, or a guest) to a team, its files and its channels.
func TestATeamsTeamMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_TEAM_MEMBER", "adds a member to a team")
}

func TestATeamsBulkTeamMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_TEAM_MEMBERS_BULK", "adds members to a team")
}

// Adds a member to a channel: a private or shared channel's messages and files.
func TestATeamsChannelMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_MEMBER_TO_CHANNEL", "adds a member to a channel")
}

// Adds a member to a chat, with the chat's history visible from a date it's given.
func TestATeamsChatMemberAddShowsTheChatsHistory(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_CHAT_MEMBER", "adds a member to a chat")
}

// POST /groups/{id}/members/$ref: the group's mailbox, files and the resources it's granted.
func TestAMicrosoftGroupMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_GROUP_MEMBER", "adds a user to a group")
}
