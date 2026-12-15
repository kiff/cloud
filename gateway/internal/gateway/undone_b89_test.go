package gateway

import "testing"

// Batch 89: a codespaces secret of the person's own, opened to more repositories or written
// over. Each floors at irreversible, as the organization's and the repository's twins already
// do (GITHUB_ADD_SELECTED_REPOSITORY_TO_ORGANIZATION_SECRET, GITHUB_CREATE_OR_UPDATE_A_REPOSITORY_SECRET):
// once a repository's codespaces can read the secret, taking the repository back off doesn't
// unread it, and a value written over is gone.

// PUT /user/codespaces/secrets/{secret_name}/repositories/{repository_id}: the repository's
// codespaces get the secret.
func TestAUserSecretOpenedToARepositoryHandsOutAccess(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_ADD_SELECTED_REPOSITORY_TO_USER_SECRET", "adds a repository to a user secret")
}

// PUT /user/codespaces/secrets/{secret_name}: writes the value over, and with
// selected_repository_ids opens it to those repositories.
func TestAUserSecretWrittenOverOrOpenedHandsOutAccess(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_CREATE_OR_UPDATE_A_SECRET_FOR_THE_AUTHENTICATED_USER", "creates or updates a user secret")
}

// PUT /user/codespaces/secrets/{secret_name}/repositories: replaces the repositories that get
// the secret, any number of them at once.
func TestAUserSecretsRepositoriesSetHandsOutAccess(t *testing.T) {
	sharedAccessFloors(t, "github", "GITHUB_SET_SELECTED_REPOSITORIES_FOR_A_USER_SECRET", "sets the repositories for a user secret")
}
