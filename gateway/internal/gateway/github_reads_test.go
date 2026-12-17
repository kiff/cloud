package gateway

import "testing"

// githubCredentialReads put a credential in the run's record: the token check
// answers the live token it checks, and the connection's credential check isn't
// shown to answer a status alone. Each asks every call.
var githubCredentialReads = []string{"GITHUB_CHECK_TOKEN", "GITHUB_VALIDATE_CREDENTIAL"}

// githubHeldReads answer no token and no link that opens without GitHub's
// sign-in: status checks with no body, the API's URL templates, a comparison
// whose raw_url is a page behind the repository's sign-in, which repositories
// can use an organization secret (never its value), and a markdown render.
// Their names have no verb a rule knows, so
// without a row each is held as unknown and asked on every call; held by
// review, a Card's count answers it.
var githubHeldReads = []string{
	"GITHUB_API_ROOT", "GITHUB_CHECK_FOLLOWING", "GITHUB_CHECK_IF_GIST_IS_STARRED",
	"GITHUB_CHECK_IF_PULL_REQUEST_HAS_BEEN_MERGED", "GITHUB_CHECK_IF_PULL_REQUEST_MERGED",
	"GITHUB_CHECK_REPOSITORY_STARRED", "GITHUB_COMPARE_TWO_COMMITS",
	"GITHUB_MANAGE_SECRETS_IN_SELECTED_REPOSITORIES", "GITHUB_RENDER_A_MARKDOWN_DOCUMENT",
}

func TestEachGitHubReadThatAnswersACredentialAsksEveryCall(t *testing.T) {
	for _, n := range githubCredentialReads {
		for _, ro := range []bool{true, false} {
			tool := githubTool(n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("github", n); !ok || tt.handsOut != HandsOutCredential {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutCredential)
		}
	}
}

func TestEachHeldGitHubReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(githubHeldReads) != 9 {
		t.Fatalf("%d held reads, want 9", len(githubHeldReads))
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
