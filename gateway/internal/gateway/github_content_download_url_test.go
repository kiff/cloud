package gateway

import "testing"

// GitHub's contents read answers download_url beside a file's details. For a
// private repository that URL carries its own token and answers the file to
// anyone holding it, with no sign-in (checked on a private repository: two
// GETs with no credential both answered 200); GitHub's reference says only
// that "download URLs expire and are meant to be used just once". A read
// that answers it hands out a link, which a Card's count must not answer:
// such a call asks on every call. The test fails until it does.
func TestAGitHubContentsReadThatAnswersItsDownloadURLAsksEveryCall(t *testing.T) {
	tool := realTool{"github", "GITHUB_GET_REPOSITORY_CONTENT", "answers a no-sign-in download link for a private file"}.managed()
	tool.ReadOnly = true
	p, err := tool.params(map[string]any{"owner": "o", "repo": "r", "path": "README.md"})
	if err != nil {
		t.Fatal(err)
	}
	if !asksEveryCall(p) {
		t.Errorf("GITHUB_GET_REPOSITORY_CONTENT: a Card's count answers it (%s=%v)", ClassParam, p[ClassParam])
	}
}
