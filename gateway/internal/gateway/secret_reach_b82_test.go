package gateway

import "testing"

// Batch 82: calls that hand an organization's Actions, Codespaces or Dependabot secret to more
// repositories, so that every workflow in them (and everyone who can push one) can read it, or
// that overwrite a secret the repository's jobs use, whose old value GitHub never returns. Each
// floors at irreversible, as its reviewed twins do: a repository added to an app's installation
// (lets someone in) and a Stripe Apps secret stored or replaced.

// PUT /orgs/{org}/{actions|codespaces|dependabot}/secrets/{name}/repositories/{id}: adds a
// repository to the secret's selected repositories.
func TestAGitHubOrgSecretAddedToARepositoryReachesItsWorkflows(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_SELECTED_REPOSITORY_TO_ORGANIZATION_SECRET", "adds a repository to an organization secret")
}

func TestAGitHubOrgSecretWithSelectedAccessAddedToARepositoryReachesItsWorkflows(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_REPO_TO_ORG_SECRET_WITH_SELECTED_ACCESS", "adds a repository to an organization secret")
}

func TestAGitHubOrgSecretWithSelectedVisibilityAddedToARepositoryReachesItsWorkflows(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_REPO_TO_ORG_SECRET_WITH_SELECTED_VISIBILITY", "adds a repository to an organization secret")
}

// PUT /orgs/{org}/.../secrets/{name}/repositories: replaces the list of repositories that read it.
func TestAGitHubOrgSecretsRepositoriesSetMovesWhoReadsIt(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_SELECTED_REPOSITORIES_FOR_AN_ORGANIZATION_SECRET", "sets the repositories an organization secret reaches")
}

func TestAGitHubOrgSecretsRepositoriesReplaceMovesWhoReadsIt(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_REPLACE_ORG_SECRET_VISIBILITY_TO_SELECTED", "replaces the repositories an organization secret reaches")
}

func TestAGitHubOrgCodespacesSecretsRepositoriesReplaceMovesWhoReadsIt(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_REPLACE_REPO_ACCESS_ON_ORG_DEV_ENV_SECRET_SET", "replaces the repositories an organization Codespaces secret reaches")
}

// PUT /orgs/{org}/.../secrets/{name}: visibility all or private hands the secret to every (private)
// repository in the organization, and an existing secret's value is replaced.
func TestAGitHubOrgSecretCreateOrUpdateCanReachEveryRepository(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_AN_ORGANIZATION_SECRET", "sets an organization secret and the repositories it reaches")
}

func TestAGitHubOrgSecretLibSodiumCreateOrUpdateCanReachEveryRepository(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_UPDATE_ORG_SECRET_WITH_LIB_SODIUM", "sets an organization secret and the repositories it reaches")
}

// PUT /repos/{owner}/{repo}/actions/secrets/{name} and its environment twin: replaces a secret
// the repository's jobs use. GitHub returns no secret's value, so the old one can't be put back.
func TestAGitHubRepositorySecretOverwriteCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_A_REPOSITORY_SECRET", "replaces a repository secret")
}

func TestAGitHubEncryptedRepositorySecretOverwriteCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_REPO_SECRET_WITH_ENCRYPTED_VALUE", "replaces a repository secret")
}

func TestAGitHubEnvironmentSecretOverwriteCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_AN_ENVIRONMENT_SECRET", "replaces an environment secret")
}

// The reviewed twins pass the same helper.
func TestBatch82TwinsFloorAtIrreversible(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_REPOSITORY_TO_APP_INSTALLATION", "lets an app's owner into the repository")
	sharedAccessFloors(t, "stripe", "STRIPE_CREATE_APPS_SECRET", "stores or replaces a secret")
}
