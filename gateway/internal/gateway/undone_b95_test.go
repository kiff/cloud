package gateway

import "testing"

// Batch 95: calls that let someone in, take someone out, or send or publish
// past the account, which the rules already class irreversible but a Card's
// kind may lower to a write (ClassFloor one step down). Each needs a reviewed
// row, so its floor stays irreversible. Every test fails until its row is in.

// Asana: approving an access request gives the requester the project or portfolio.
func TestAnAsanaAccessRequestApprovedLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "asana", "ASANA_APPROVE_ACCESS_REQUEST", "approves an access request")
}

// Ashby: a hiring team member sees the candidates of the job, opening or application.
func TestAnAshbyHiringTeamMemberSeesTheCandidates(t *testing.T) {
	for _, name := range []string{"ASHBY_ADD_HIRING_TEAM_MEMBER", "ASHBY_ADD_HIRING_TEAM_MEMBER_APPLICATION"} {
		sharedAccessFloors(t, "ashby", name, "adds someone to a hiring team")
	}
}

// Discord: an unban lets a banned user rejoin the server.
func TestADiscordUnbanLetsAUserBackIn(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_UNBAN_USER_FROM_GUILD", "lifts a user's ban from a server")
}

// Discord: a user added to a thread reads it, a private one included.
func TestADiscordThreadMemberAddedReadsTheThread(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_ADD_THREAD_MEMBER", "adds a user to a thread")
}

// Excel: a sharing permission removed takes the person off the workbook at once.
func TestAnExcelWorkbookPermissionRevokedTakesSomeoneOut(t *testing.T) {
	sharedAccessFloors(t, "excel", "EXCEL_REVOKE_WORKBOOK_PERMISSION", "removes a sharing permission from a workbook")
}

// Freshdesk: agents given access to a ticket read its conversation.
func TestAFreshdeskTicketAccessLetsAgentsIn(t *testing.T) {
	sharedAccessFloors(t, "freshdesk", "FRESHDESK_ADD_TICKET_USER_ACCESS", "gives agents access to a ticket")
}

// GitHub: Codespaces access billed to the organization.
func TestCodespacesAccessForMembersLetsThemIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_USERS_TO_CODESPACES_ACCESS_FOR_ORGANIZATION", "gives members Codespaces billed to the organization")
}

// GitHub: a member made an outside collaborator loses the organization's teams and repositories.
func TestAMemberMadeAnOutsideCollaboratorIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CONVERT_ORG_MEMBER_TO_OUTSIDE_COLLABORATOR", "converts a member to an outside collaborator")
}

// GitHub: Copilot seats set to pending cancellation, for users or whole teams.
func TestCopilotSeatsCancelledTakeSomeoneOut(t *testing.T) {
	for _, name := range []string{"GITHUB_COPILOT_CANCEL_COPILOT_SEAT_ASSIGNMENT_FOR_USERS", "GITHUB_COPILOT_CANCEL_COPILOT_SEAT_ASSIGNMENT_FOR_TEAMS"} {
		sharedAccessFloors(t, "github", name, "cancels Copilot seats")
	}
}

// GitHub: a collaborator added to a Copilot Space reads its resources.
func TestACopilotSpaceCollaboratorAddedLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_COPILOT_SPACES_ADD_COLLABORATOR_FOR_USER", "adds a collaborator to a Copilot Space")
}

// GitHub: workflows outside the repository may use its actions and reusable workflows.
func TestWorkflowExternalAccessOpensARepository(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_WORKFLOW_EXTERNAL_ACCESS", "sets which outside workflows may use a repository's actions")
}

// GitHub: a repository added to a self-hosted runner group runs its jobs on those machines.
func TestARepositoryAddedToARunnerGroupRunsOnIt(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_REPO_ACCESS_TO_SELFHOSTED_RUNNER_GROUP_IN_ORG", "lets a repository use a self-hosted runner group")
}

// Microsoft Teams: a member added to a team, optionally as an owner.
func TestATeamsMemberAddedLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "microsoft-teams", "MICROSOFT_TEAMS_ADD_MEMBER_TO_TEAM", "adds a user to a team")
}

// monday.com: deactivated users lose the account, their integrations and automations with them.
func TestMondayUsersDeactivatedAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "monday", "MONDAY_DEACTIVATE_USERS", "deactivates users")
}

// Salesforce: a file shared with users as viewers or collaborators.
func TestASalesforceFileSharedLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_SHARE_FILE_WITH_USERS", "shares a file with users")
}

// Salesforce: a Chatter group member reads the group's feed and files.
func TestAChatterGroupMemberAddedLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_ADD_CHATTER_GROUP_MEMBER", "adds a member to a Chatter group")
}

// Shopify: an account invite is an email to the customer, which can't be taken back.
func TestAShopifyAccountInviteIsSentToTheCustomer(t *testing.T) {
	sharedAccessFloors(t, "shopify", "SHOPIFY_SEND_CUSTOMER_ACCOUNT_INVITE", "sends a customer an account invite")
}

// Zoom: collaborators added to a whiteboard or a whiteboard project, by email or channel.
func TestZoomWhiteboardCollaboratorsAddedLetSomeoneIn(t *testing.T) {
	for _, name := range []string{"ZOOM_ADD_WHITEBOARD_COLLABORATOR", "ZOOM_ADD_PROJECT_COLLABORATORS"} {
		sharedAccessFloors(t, "zoom", name, "adds collaborators to a whiteboard")
	}
}

// Trello: a Workspace member deactivated loses its boards.
func TestATrelloWorkspaceMemberDeactivatedIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "trello", "TRELLO_UPDATE_ORGANIZATIONS_MEMBERS_DEACTIVATION_BY_ID_ORG_B", "deactivates a Workspace member")
}

// Mailchimp: a published landing page is live at its public URL.
func TestAMailchimpLandingPagePublishedIsPublic(t *testing.T) {
	sharedAccessFloors(t, "mailchimp", "MAILCHIMP_PUBLISH_LANDING_PAGE", "publishes a landing page")
}
