package gateway

import "testing"

// githubHeldReads answer no token and no link that opens without GitHub's
// sign-in: status checks with no body, the API's URL templates, a comparison
// whose raw_url is a page behind the repository's sign-in, which repositories
// can use an organization secret (never its value), a markdown render, and the
// connection's own credential check. Their names have no verb a rule knows, so
// without a row each is held as unknown and asked on every call; held by
// review, a Card's count answers it.
var githubHeldReads = []string{
	"GITHUB_API_ROOT", "GITHUB_CHECK_FOLLOWING", "GITHUB_CHECK_IF_GIST_IS_STARRED",
	"GITHUB_CHECK_IF_PULL_REQUEST_HAS_BEEN_MERGED", "GITHUB_CHECK_IF_PULL_REQUEST_MERGED",
	"GITHUB_CHECK_REPOSITORY_STARRED", "GITHUB_CHECK_TOKEN", "GITHUB_COMPARE_TWO_COMMITS",
	"GITHUB_MANAGE_SECRETS_IN_SELECTED_REPOSITORIES", "GITHUB_RENDER_A_MARKDOWN_DOCUMENT",
	"GITHUB_VALIDATE_CREDENTIAL",
}

func TestEachHeldGitHubReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(githubHeldReads) != 11 {
		t.Fatalf("%d held reads, want 11", len(githubHeldReads))
	}
	for _, n := range githubHeldReads {
		tool := githubTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := githubTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
