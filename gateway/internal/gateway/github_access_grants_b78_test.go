package gateway

import "testing"

// Batch 78: GitHub calls that let someone outside the account into a
// repository or an organization, answer a runner credential, or publish a
// repository's files. Each is approved at the write floor, or with no per-call
// ask, while a reviewed twin in the same app holds the same effect higher.

// Adds a GitHub user as a collaborator on a repository, with any permission up
// to admin on an organization's repository: once the invitation is accepted,
// that person reads the repository, or writes to it, until removed. The
// reviewed deploy key, which lets in whoever holds a key, asks each call.
func TestAGitHubRepositoryCollaboratorLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_A_REPOSITORY_COLLABORATOR", "adds a repository collaborator")
}

// Adds a GitHub user to an organization: they get an email invitation and, on
// accepting, the organization's base permission on its repositories.
// GITHUB_ORGS_CREATE_INVITATION, the same invitation, floors at irreversible.
func TestAGitHubOrganizationMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ORGS_SET_MEMBERSHIP_FOR_USER", "sets a user's organization membership")
}

// Adds a GitHub user to a team; GitHub's reference: a person outside the
// organization gets "an invitation to the person via email", and on accepting
// gets the team's repositories.
func TestAGitHubTeamMembershipLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_OR_UPDATE_TEAM_MEMBERSHIP_FOR_USER", "adds a user to a team")
}

// PUT /user/installations/{installation_id}/repositories/{repository_id}: the
// app's installation gains access to the repository, so the app's owner, an
// outside party, reads or writes it with the installation's tokens.
func TestAGitHubAppInstallationRepositoryLetsTheAppIn(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_REPOSITORY_TO_APP_INSTALLATION", "adds a repository to an app installation")
}

// POST /repos/{owner}/{repo}/actions/runners/generate-jitconfig answers
// encoded_jit_config, "a configuration that can be passed to the runner
// application at startup": whoever holds it brings up a runner that takes the
// repository's next matching job and its secrets. The registration token, which
// does the same through config.sh, asks each call.
func TestAGitHubRepositoryJITRunnerConfigAsksAsTheRegistrationTokenDoes(t *testing.T) {
	linkAsksAsTwin(t, "github", "GITHUB_CREATE_JIT_RUNNER_CONFIG", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY")
}

// The organization's twin, POST /orgs/{org}/actions/runners/generate-jitconfig.
func TestAGitHubOrganizationJITRunnerConfigAsksAsTheRegistrationTokenDoes(t *testing.T) {
	linkAsksAsTwin(t, "github", "GITHUB_CONFIGURE_JIT_RUNNER_FOR_ORG", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_AN_ORGANIZATION")
}

// GitHub's docs: "GitHub Pages sites are publicly available on the internet,
// even if the repository for the site is private" (private Pages only on
// Enterprise Cloud). Creating the site publishes the branch it names: the
// publish standard KIFF's rows hold at irreversible (does: outside).
func TestAGitHubPagesSitePublishesTheBranch(t *testing.T) {
	standingSettingFloors(t, "github", "GITHUB_CREATE_A_GITHUB_PAGES_SITE", "creates a GitHub Pages site", ClassIrreversible)
}

// Its create-or-update twin, whose source_branch moves the public site to
// another branch.
func TestAGitHubPagesSiteUpdatePublishesTheBranch(t *testing.T) {
	standingSettingFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_GITHUB_PAGES_SITE", "creates or updates a GitHub Pages site", ClassIrreversible)
}

// Controls: the reviewed twins pass the same helpers.
func TestGitHubAccessGrantTwinsPassTheB78Helpers(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_A_DEPLOY_KEY", "adds a deploy key")
	linkAsksAsTwin(t, "github", "GITHUB_CREATE_A_DEPLOY_KEY", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY")
	linkAsksAsTwin(t, "github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_AN_ORGANIZATION", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY")
	standingSettingFloors(t, "shopify", "SHOPIFY_PUBLISH_PRODUCT_LISTING", "publishes a product listing", ClassIrreversible)
}
