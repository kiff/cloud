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

// Each row holds its read: asked every call, and the person may not say it
// only reads.
func TestASecretGistReadAsksEveryCall(t *testing.T) {
	for _, n := range []string{"GITHUB_GET_GIST", "GITHUB_GET_GIST_REVISION"} {
		tool := realTool{"github", n, "answers a secret gist's links"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		c, by := tool.ClassBy()
		if !asksEveryCall(p) || tool.PersonMaySayRead(c, by) {
			t.Errorf("%s: not held by its hands_out row", n)
		}
	}
}
