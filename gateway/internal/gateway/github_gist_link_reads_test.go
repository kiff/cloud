package gateway

import "testing"

// A gist read answers the gist's own links (html_url, git_pull_url, each
// file's raw_url). GitHub's docs on secret gists: "Secret gists aren't
// private. If you send the URL of a secret gist to a friend, they'll be able
// to see it." So a secret gist's read hands out a link that opens it, and
// every later revision, with no sign-in.
func TestASecretGistReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "github", "GITHUB_GET_GIST", "GITHUB_GET_GIST_REVISION")
}
