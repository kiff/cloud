package gateway

import "testing"

// Batch 81: calls that let a new person into a project or an organization, give an existing
// member an admin role, or answer a database password. Each floors at irreversible, as its
// reviewed twin does (an organization invitation, a workspace admin set).

// Supabase's cli/login-role answers a role and its temporary password for the project's database.
func TestASupabaseLoginRoleHandsOutADatabasePassword(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_CREATE_LOGIN_ROLE", "answers a database password")
}

// database/jit/invite invites an outside person's email to assume database roles.
func TestASupabaseJitInviteLetsAnOutsidePersonIntoTheDatabase(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_INVITE_EXTERNAL_JIT_ACCESS", "invites a person to the database")
}

// database/jit (PUT) changes which roles a person may assume, and for how long.
func TestASupabaseJitRoleChangeRaisesDatabaseAccess(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_UPDATE_JIT_ACCESS", "changes the database roles a person may assume")
}

// A SAML provider with domains signs that identity provider's people in to the project's auth.
func TestASupabaseSsoProviderCreateLetsItsPeopleSignIn(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_CREATE_SSO_PROVIDER", "adds a sign-in provider")
}

// Updating its metadata or domains moves who that provider signs in.
func TestASupabaseSsoProviderUpdateMovesWhoSignsIn(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_UPDATE_SSO_PROVIDER", "changes a sign-in provider")
}

// SCIM's Users POST makes a new organization member from an email.
func TestASentryScimUserCreateLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_CREATE_USER_FOR_SAML_INTEGRATION", "adds an organization member")
}

// An organization membership for an existing Cal.com user, accepted on their behalf.
func TestACalOrganizationMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "cal", "CAL_CREATE_MEMBERSHIP_FOR_ORGANIZATION", "adds an organization member")
}

// An organization role, such as admin on every repository, given to a member or outside collaborator.
func TestAGithubOrganizationRoleRaisesAMember(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ASSIGN_ORGANIZATION_ROLE_TO_USER", "gives an organization role")
}

// A team's permission on a repository, admin included.
func TestAGithubTeamRepositoryPermissionRaisesATeam(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_OR_UPDATE_TEAM_REPOSITORY_PERMISSIONS", "gives a team a repository permission")
}

// users' roles, admin included, on the account.
func TestAMondayUserRoleChangeRaisesAMember(t *testing.T) {
	sharedAccessFloors(t, "monday", "MONDAY_UPDATE_USERS_ROLE", "changes users' roles")
}

// members/set_admin_permissions: a team member made a team admin.
func TestADropboxTeamAdminRoleRaisesAMember(t *testing.T) {
	sharedAccessFloors(t, "dropbox", "DROPBOX_UPDATE_TEAM_MEMBER_ADMIN_PERMISSIONS", "makes a member a team admin")
}

// A guild role given to a member, which may carry the server's administrator permission.
func TestADiscordMemberRoleRaisesAMember(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_ADD_GUILD_MEMBER_ROLE", "gives a member a role")
}

// Controls: the reviewed twins already floor at irreversible.
func TestAGithubOrganizationMembershipSetFloorsAtIrreversible(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ORGS_SET_MEMBERSHIP_FOR_USER", "invites into the organization")
}

func TestASlackAdminSetFloorsAtIrreversible(t *testing.T) {
	sharedAccessFloors(t, "slack", "SLACK_SET_ADMIN_USER", "makes a person an admin")
}
