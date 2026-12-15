package gateway

import "testing"

// Batch 80: calls that let a new person sign in to an account: an email
// address they own added to it (which then receives its password resets), a
// user's sign-in domain moved, a guest invited by email, or a password set or
// returned. Each is approved at the write floor, while KIFF's reviewed twins for
// the same effect, GitHub's repository collaborator (does: lets_in) and
// Supabase's database password (hands_out: credential), hold at irreversible.

// POST /api/v2/users/{user_id}/identities: an agent "can add an identity to any
// user profile", an email address included, and may make it primary when it is
// created. The address's owner verifies it and signs in through it.
func TestAZendeskIdentityAddedToAUserLetsItsOwnerIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_USER_IDENTITY", "adds an identity to a user")
}

// POST /api/v2/end_users/{user_id}/identities: the same for an end user's own
// profile.
func TestAZendeskEndUserIdentityLetsItsOwnerIn(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_END_USER_IDENTITY", "adds an identity to an end user")
}

// POST /user/emails: once its owner verifies it, the address is a backup email,
// and "all verified emails are considered backup email addresses" that can
// request a new password.
func TestAGithubEmailAddedToTheAccountLetsItsOwnerIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_EMAIL_ADDRESS_FOR_AUTHENTICATED_USER", "adds an email address to the account")
}

// update_email_domain: moves the named users' email, which they sign in with,
// to a new domain. Whoever holds mail at that domain gets their resets.
func TestAMondayEmailDomainChangeMovesSignIn(t *testing.T) {
	sharedAccessFloors(t, "monday", "MONDAY_UPDATE_EMAIL_DOMAIN", "updates users' email domain")
}

// POST /team/{team_id}/guest: invites a person by email into the workspace as
// a guest.
func TestAClickupGuestInviteLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "clickup", "CLICKUP_INVITE_GUEST_TO_WORKSPACE", "invites a guest to a workspace")
}

// POST /sobjects/User/{id}/password sets the password given; with none,
// DELETE resets it and answers the new one. Either way the caller holds a
// working password for that user.
func TestASalesforceUserPasswordSetHandsOutASignIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_SET_USER_PASSWORD", "sets a user's password")
}

// POST /sobjects/SelfServiceUser/{id}/password: the same for a self-service
// user.
func TestASalesforceSelfServicePasswordSetHandsOutASignIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_SET_SELF_SERVICE_USER_PASSWORD", "sets a self-service user's password")
}

// DELETE /sobjects/SelfServiceUser/{id}/password: resets it and answers the
// new password.
func TestASalesforceSelfServicePasswordResetHandsOutASignIn(t *testing.T) {
	sharedAccessFloors(t, "salesforce", "SALESFORCE_RESET_SELF_SERVICE_USER_PASSWORD", "resets a self-service user's password")
}

// Control: GitHub's repository collaborator, reviewed as lets_in.
func TestAGithubCollaboratorFloorsAtIrreversible(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_A_REPOSITORY_COLLABORATOR", "adds a collaborator")
}
