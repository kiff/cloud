package gateway

import "testing"

// The signed-in gist list answers every gist of the account, secret ones
// included, each with its html_url and its files' raw_url, and those open
// with no sign-in: proved on a test account with a gist-only token. So it
// hands out links as GITHUB_GET_GIST does, and asks every call at an
// irreversible floor, read-only or not.
func TestTheSignedInGistListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_LIST_GISTS_FOR_THE_AUTHENTICATED_USER", "lists every gist, secret ones too, with their links", map[string]any{"per_page": 100})
}
