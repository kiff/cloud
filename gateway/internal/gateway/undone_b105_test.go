package gateway

import "testing"

// Batch 105: GitHub's SBOM fetch answers a 302 to a pre-signed blob URL that
// opens the whole SPDX document with no sign-in until it expires, whatever the
// repository's visibility.
func TestAGithubSbomFetchAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_DEPENDENCY_GRAPH_FETCH_SBOM_REPORT", "answers a pre-signed link to the repository's SBOM", map[string]any{"owner": "o", "repo": "r", "sbom_uuid": "u"})
}
