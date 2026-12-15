package gateway

import "testing"

// Batch 79: calls that invite a new person, by email, into an account's
// workspace, team, company or organization. Each is approved at the write floor,
// while KIFF's reviewed twin for the same effect, Slack's invite to a workspace
// (does: lets_in), holds it at irreversible.

// POST /workspaces/{workspace_gid}/addUser: the user may be named by email, and
// Asana answers "the full user record for the invited user". Once in, they see
// the workspace's public projects and teams.
func TestAnAsanaWorkspaceInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_USER_TO_WORKSPACE", "adds a user to a workspace")
}

// team/members/add_v2: up to 20 new members by email, each sent an invitation
// to join the team, with a role up to team admin, and the team's shared
// folders once in.
func TestADropboxTeamMemberInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_ADD_TEAM_MEMBERS", "adds team members")
}

// POST /v1/users: "Adds a new user to the company" by email, with `access` up
// to admin on the company's apps.
func TestAPipedriveUserInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "pipedrive", "PIPEDRIVE_ADD_USER", "adds a user to the company")
}

// POST /api/0/organizations/{org}/members/: invites an email to the
// organization, with an organization role and team roles.
func TestASentryMemberInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_ADD_ORGANIZATION_MEMBER_VIA_EMAIL", "invites an organization member")
}

// POST /users: invites a team member by email into the organization, with the
// role_id given, up to admin, so they see its books.
func TestAZohoBooksUserInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "zoho-books", "ZOHO_BOOKS_CREATE_USER", "adds a user to the organization")
}

// The same in Zoho Invoice: "The user will receive an invitation email."
func TestAZohoInvoiceUserInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "zoho-invoice", "ZOHO_INVOICE_CREATE_USER", "adds a user to the organization")
}

// The control: KIFF's reviewed twin passes the same helper.
func TestASlackWorkspaceInviteFloorsAtIrreversible(t *testing.T) {
	sharedAccessFloors(t, "slack", "SLACK_INVITE_USER_TO_WORKSPACE", "invites a user to the workspace")
}
