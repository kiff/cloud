package gateway

import "testing"

// accessReadIsHeld: a read of who can get into something (an app let in, a
// group's members and their roles, who a channel or files may be shared
// with) is held on every app, as a person's own address book is: it's never
// a plain read a Card's read opening lets through.
func accessReadIsHeld(t *testing.T, app, name, does string) {
	t.Helper()
	tool := realTool{app, name, does}.managed()
	tool.ReadOnly = true
	if c, by := tool.ClassBy(); c == ClassRead {
		t.Errorf("%s (%s): %s by %s, want held", name, does, c, by)
	}
}

func TestCalendlysGroupRelationshipIsHeld(t *testing.T) {
	accessReadIsHeld(t, "calendly", "CALENDLY_GET_GROUP_RELATIONSHIP", "a member's role in a group: owner, admin or member")
}

func TestCalendlysGroupRelationshipsAreHeld(t *testing.T) {
	accessReadIsHeld(t, "calendly", "CALENDLY_LIST_GROUP_RELATIONSHIPS", "who is in each group, and with what role")
}

func TestSlacksApprovedAppsAreHeld(t *testing.T) {
	accessReadIsHeld(t, "slack", "SLACK_LIST_ADMIN_APPS_APPROVED", "the apps let into the workspace")
}

func TestSlacksAppRequestsAreHeld(t *testing.T) {
	accessReadIsHeld(t, "slack", "SLACK_LIST_ADMIN_APPS_REQUESTS", "the apps people asked to let in, and who asked")
}

func TestSlacksIdPGroupsOnAChannelAreHeld(t *testing.T) {
	accessReadIsHeld(t, "slack", "SLACK_LIST_IDP_GROUPS_LINKED_TO_CHANNEL", "the directory groups that may get into a private channel")
}

func TestZendesksSharingAgreementsAreHeld(t *testing.T) {
	accessReadIsHeld(t, "zendesk", "ZENDESK_GET_ZENDESK_SHARING_AGREEMENTS", "the other accounts tickets are shared with")
}

func TestDropboxsSharingAllowlistIsHeld(t *testing.T) {
	accessReadIsHeld(t, "dropbox", "DROPBOX_LIST_SHARING_ALLOWLIST", "the domains and addresses the team's files may be shared with")
}

func TestGitHubsAppsWithAccessToAProtectedBranchAreHeld(t *testing.T) {
	accessReadIsHeld(t, "github", "GITHUB_LIST_APPS_WITH_ACCESS_TO_THE_PROTECTED_BRANCH", "the apps that may push to a protected branch")
}

func TestTeamsServicePrincipalsAreHeld(t *testing.T) {
	accessReadIsHeld(t, "microsoft-teams", "MICROSOFT_TEAMS_LIST_SERVICE_PRINCIPALS", "the apps let into the tenant, with their permissions")
}
