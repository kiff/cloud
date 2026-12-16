package gateway

import "testing"

// Batch 94: calls that delete for good, take someone out, or can't be taken
// back, which the rules already class irreversible but a Card's kind may
// lower to a write (ClassFloor one step down). Each needs a reviewed row, so
// its floor stays irreversible. Every test fails until its row is in.

// GitHub: a Copilot Space deleted is gone with its resources and settings; GitHub says it can't be undone.
func TestACopilotSpaceDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_COPILOT_SPACES_DELETE_FOR_USER", "deletes a Copilot Space")
}

func TestACopilotSpaceResourceDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_COPILOT_SPACES_DELETE_RESOURCE_FOR_USER", "deletes a resource from a Copilot Space")
}

// A collaborator removed from a Space loses it at once (does: takes_out).
func TestACopilotSpaceCollaboratorRemovedIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_COPILOT_SPACES_REMOVE_COLLABORATOR_FOR_USER", "removes a collaborator from a Copilot Space")
}

func TestATeamsCopilotCustomizationDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_COPILOT_DELETE_COPILOT_TEAM_CUSTOMIZATIONS", "deletes a team's Copilot customization")
}

func TestAMigrationArchiveDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_MIGRATIONS_DELETE_ARCHIVE_FOR_AUTHENTICATED_USER", "deletes a migration archive")
}

func TestAUserProjectItemDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_PROJECTS_DELETE_ITEM_FOR_USER", "deletes an item from a project")
}

// Artifact attestations deleted, one, by digest or in bulk: the provenance is gone.
func TestAttestationsDeletedAreGone(t *testing.T) {
	for _, name := range []string{"GITHUB_USERS_DELETE_ATTESTATIONS_BULK", "GITHUB_USERS_DELETE_ATTESTATIONS_BY_ID", "GITHUB_USERS_DELETE_ATTESTATIONS_BY_SUBJECT_DIGEST"} {
		sharedAccessFloors(t, "github", name, "deletes artifact attestations")
	}
}

// An issue field or type deleted takes its values off every issue that carried it.
func TestAUsersIssueFieldOrTypeDeletedIsGone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_USERS_DELETE_ISSUE_FIELD_FOR_AUTHENTICATED_USER", "deletes an issue field")
	sharedAccessFloors(t, "github", "GITHUB_USERS_DELETE_ISSUE_TYPE_FOR_AUTHENTICATED_USER", "deletes an issue type")
}

// A member removed from an organization loses its private repositories, and their forks of them are deleted.
func TestAnOrgMemberRemovedIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ORGS_REMOVE_MEMBERSHIP_FOR_USER", "removes a user from an organization")
}

// A fine-grained token's access to the organization revoked: its owner has to ask again.
func TestATokensOrgAccessRevokedIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_UPDATE_TOKEN_ORG_ACCESS", "revokes a token's organization access")
	sharedAccessFloors(t, "github", "GITHUB_UPDATE_RESOURCE_ACCESS_WITH_TOKENS", "revokes tokens' organization access")
}

// Sentry's SCIM active=false deactivates and permanently deletes the member.
func TestASentryMemberDeactivatedIsDeleted(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_PATCH_USER_ACTIVE_STATUS_IN_ORGANIZATION", "deactivates an organization member")
}

// Zendesk: each of these says it's irreversible.
func TestAZendeskUserTakenOutOfAnOrganization(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_UNASSIGN_USER_ORGANIZATION", "removes a user from an organization")
}

func TestAZendeskCommentRedactionIsForGood(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_COMMENT_REDACTION", "redacts text from a comment")
}

func TestZendeskPushDevicesDestroyedAreGone(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_PUSH_NOTIFICATION_DEVICES_DESTROY_MANY", "unregisters push devices")
}

// Tickets marked as spam are suspended and their submitters blocked.
func TestZendeskTicketsMarkedAsSpamBlockTheirSubmitters(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_MARK_MANY_TICKETS_AS_SPAM", "marks tickets as spam")
}

// A classic automation archived can't be restarted.
func TestAMailchimpAutomationArchivedCantRestart(t *testing.T) {
	sharedAccessFloors(t, "mailchimp", "MAILCHIMP_ARCHIVE_AUTOMATION", "archives an automation")
}

// An opt-out can't be undone through the API: the contact has to opt in again themselves.
func TestAHubSpotOptOutCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_UPDATE_EMAIL_SUBSCRIPTIONS", "opts a contact out of email")
}

// A cancelled event can't be booked back, and every invitee is told.
func TestACalendlyEventCancelledTellsEveryInvitee(t *testing.T) {
	sharedAccessFloors(t, "calendly", "CALENDLY_CANCEL_SCHEDULED_EVENT", "cancels a scheduled event")
}
