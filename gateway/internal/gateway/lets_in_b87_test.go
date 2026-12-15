package gateway

import "testing"

// Batch 87: calls that let a person, team or app into something inside an organization the person
// is already in, or raise what they may do there: a project, task, goal, portfolio or team (Asana), a
// team, project or role (Sentry), a group, organization, role or sign-in (Zendesk), or a protected
// branch (GitHub). Each floors at irreversible, as its reviewed twins do (does: lets_in):
// ASANA_ADD_USER_TO_WORKSPACE, SENTRY_ADD_ORGANIZATION_MEMBER_VIA_EMAIL, the Zendesk lets_in rows,
// GITHUB_ADD_A_REPOSITORY_COLLABORATOR and GITHUB_ADD_OR_UPDATE_TEAM_MEMBERSHIP_FOR_USER.

// POST /projects/{gid}/addMembers: the users become members of the project, private ones included.
func TestAnAsanaProjectMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_MEMBERS_TO_PROJECT", "adds members to a project")
}

// POST /projects/{gid}/addFollowers: a follower who isn't a member becomes one.
func TestAnAsanaProjectFollowerAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_FOLLOWERS_TO_PROJECT", "adds followers to a project")
}

// POST /tasks/{gid}/addFollowers: a collaborator reads the task and its comments, in a private project too.
func TestAnAsanaTaskFollowerAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_FOLLOWERS_TO_TASK", "adds followers to a task")
}

// POST /goals/{gid}/addFollowers: a collaborator on a goal can see and edit it.
func TestAnAsanaGoalCollaboratorAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_FOLLOWERS_TO_GOAL", "adds collaborators to a goal")
}

// POST /portfolios/{gid}/addMembers: the users see the portfolio and what it rolls up.
func TestAnAsanaPortfolioMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_MEMBERS_FOR_PORTFOLIO", "adds members to a portfolio")
}

// POST /teams/{gid}/addUser: the user joins the team and its team-visible projects.
func TestAnAsanaTeamMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_ADD_USER_TO_TEAM", "adds a user to a team")
}

// POST /memberships: a user or team on a goal, project or portfolio, at an access level up to admin.
func TestAnAsanaMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_CREATE_MEMBERSHIP", "creates a membership")
}

// PUT /memberships/{gid}: an access level raised, so a commenter can edit or administer.
func TestAnAsanaMembershipUpdateWidensAccess(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_UPDATE_MEMBERSHIP", "updates a membership")
}

// POST /organizations/{org}/members/{id}/teams/{team}/: the member sees the team's projects and events.
func TestASentryTeamMemberAddLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_ADD_TEAM_MEMBER_IN_ORGANIZATION", "adds a member to a team")
}

// POST /projects/{org}/{project}/teams/{team}/: every member of the team gets the project.
func TestASentryTeamAddedToAProjectLetsItIn(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_ADD_TEAM_TO_PROJECT", "adds a team to a project")
}

// PUT .../teams/{team}/ with teamRole admin: the member administers the team.
func TestASentryTeamRoleSwitchCanMakeAnAdmin(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_SWITCH_TEAM_ROLE_FOR_MEMBER", "switches a member's team role")
}

// PUT /organizations/{org}/members/{id}/ with orgRole up to owner.
func TestASentryOrgRoleUpdateCanMakeAnOwner(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_UPDATE_ORGANIZATION_MEMBER_ROLE", "updates a member's organization role")
}

// POST /group_memberships: the agent sees and takes the group's tickets.
func TestAZendeskGroupMembershipLetsAnAgentIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_GROUP_MEMBERSHIPS", "adds an agent to a group")
}

// POST /organization_memberships: with shared tickets on, the user reads the organization's tickets.
func TestAZendeskOrganizationMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_ORGANIZATION_MEMBERSHIPS", "adds a user to an organization")
}

// POST /organization_memberships/create_many: the same, for many users.
func TestZendeskOrganizationMembershipsInBulkLetPeopleIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_ORGANIZATION_MEMBERSHIPS_CREATE_MANY", "adds users to organizations")
}

// POST /users/{id}/organization_memberships: the same as organization_memberships.
func TestAZendeskUsersOrganizationMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_USERS_ORGANIZATION_MEMBERSHIPS", "adds a user to an organization")
}

// POST /users: a user whose role can be agent or admin.
func TestAZendeskUserCreateCanLetAnAdminIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_ZENDESK_USER", "creates a user")
}

// POST /users/create_many: the same, for many users.
func TestZendeskUsersCreatedInBulkCanLetAdminsIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_MANY_USERS", "creates users")
}

// POST /users/create_or_update: a new user, or an existing one's role raised to agent or admin.
func TestAZendeskUserCreateOrUpdateCanMakeAnAdmin(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_OR_UPDATE_USER", "creates or updates a user")
}

// POST /users/create_or_update_many: the same, for many users.
func TestZendeskUsersCreateOrUpdateInBulkCanMakeAdmins(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_OR_UPDATE_MANY_USERS", "creates or updates users")
}

// PUT /users/{id}: role can be raised to agent or admin.
func TestAZendeskUserUpdateCanMakeAnAdmin(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_UPDATE_USER", "updates a user")
}

// PUT /users/update_many: the same, for many users.
func TestZendeskUsersUpdatedInBulkCanBeMadeAdmins(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_UPDATE_MANY_USERS", "updates users")
}

// PUT /users/{id}/identities/{id} with verified true: that address signs in as the user.
func TestAZendeskIdentityMarkedVerifiedLetsItSignIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_UPDATE_USERS_IDENTITY", "updates a user identity")
}

// PUT /users/{id}/merge: the merged user's tickets and identities move to the other user, and it can't be undone.
func TestAZendeskUserMergeHandsOverTheirTickets(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_MERGE_USERS", "merges users")
}

// POST .../protection/restrictions/users: the users may push to the protected branch.
func TestAGitHubBranchPushRestrictionUserAddLetsThemPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_USER_ACCESS_RESTRICTIONS", "adds users who may push to a protected branch")
}

// PUT .../protection/restrictions/users: the same, replacing the list.
func TestAGitHubBranchPushRestrictionUserSetLetsThemPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_USER_ACCESS_RESTRICTIONS", "sets users who may push to a protected branch")
}

// POST .../protection/restrictions/teams: the teams may push to the protected branch.
func TestAGitHubBranchPushRestrictionTeamAddLetsThemPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_TEAM_ACCESS_RESTRICTIONS", "adds teams who may push to a protected branch")
}

// PUT .../protection/restrictions/teams: the same, replacing the list.
func TestAGitHubBranchPushRestrictionTeamSetLetsThemPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_TEAM_ACCESS_RESTRICTIONS", "sets teams who may push to a protected branch")
}

// POST .../protection/restrictions/apps: the apps may push to the protected branch.
func TestAGitHubBranchPushRestrictionAppAddLetsItPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_APP_ACCESS_RESTRICTIONS", "adds apps that may push to a protected branch")
}

// PUT .../protection/restrictions/apps: the same, replacing the list.
func TestAGitHubBranchPushRestrictionAppSetLetsItPush(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_APP_ACCESS_RESTRICTIONS", "sets apps that may push to a protected branch")
}
