package gateway

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

func githubTool(name string, readOnly bool) Tool {
	return Tool{Name: strings.ToLower(name), VendorTool: name, App: "github", ReadOnly: readOnly, Universal: true}
}

// GitHub's reviewed noun rows: "user" in a read planque marks read-only is
// the path segment a user's own packages, events, repositories, projects and
// subscriptions hang from, and "card" is a project board's card, never a
// payment card. Every served GitHub read that a "user" alone raised, and
// that answers what hangs from a user, is a read.
func TestGitHubsReadsOfWhatHangsFromAUserAreReads(t *testing.T) {
	for _, name := range []string{
		"GITHUB_GET_A_PACKAGE_FOR_A_USER",
		"GITHUB_GET_A_PACKAGE_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_GET_A_PACKAGE_VERSION_FOR_A_USER",
		"GITHUB_GET_A_PACKAGE_VERSION_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_GET_A_PROJECT_CARD",
		"GITHUB_GET_A_THREAD_SUBSCRIPTION_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_GET_BILLING_USAGE_REPORT_USER",
		"GITHUB_GET_GITHUB_BILLING_PREMIUM_REQUEST_USAGE_REPORT_USER",
		"GITHUB_GET_GITHUB_BILLING_USAGE_SUMMARY_FOR_USER",
		"GITHUB_GET_USERS_ATTESTATIONS",
		"GITHUB_GET_USERS_PROJECTS_V2",
		"GITHUB_GET_USER_PROJECT_ITEM",
		"GITHUB_LIST_CODESPACES_FOR_A_USER_IN_ORGANIZATION",
		"GITHUB_LIST_CODESPACES_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_EVENTS_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_EVENTS_FOR_USER",
		"GITHUB_LIST_EVENTS_RECEIVED_BY_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_GISTS_FOR_A_USER",
		"GITHUB_LIST_ISSUES_ASSIGNED_TO_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_ORGANIZATIONS_FOR_A_USER",
		"GITHUB_LIST_ORGANIZATIONS_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_ORGANIZATIONS_FOR_USER",
		"GITHUB_LIST_ORGANIZATION_EVENTS_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_ORG_ISSUES_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_PACKAGES_FOR_A_USER",
		"GITHUB_LIST_PACKAGES_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_PACKAGE_VERSIONS_FOR_A_PACKAGE_OWNED_BY_A_USER",
		"GITHUB_LIST_PROJECT_FIELDS_FOR_USER",
		"GITHUB_LIST_PROJECT_ITEMS_FOR_USER",
		"GITHUB_LIST_PROJECT_VIEW_ITEMS_FOR_USER",
		"GITHUB_LIST_PUBLIC_EVENTS_FOR_A_USER",
		"GITHUB_LIST_PUBLIC_EVENTS_RECEIVED_BY_A_USER",
		"GITHUB_LIST_REPOSITORIES_FOR_A_USER",
		"GITHUB_LIST_REPOSITORIES_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_REPOSITORIES_STARRED_BY_A_USER",
		"GITHUB_LIST_REPOSITORIES_STARRED_BY_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_REPOSITORIES_WATCHED_BY_A_USER",
		"GITHUB_LIST_REPOSITORIES_WATCHED_BY_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_REPO_DEV_CONTAINER_CONFIGS_FOR_USER",
		"GITHUB_LIST_REPO_NOTIFICATIONS_FOR_AUTH_USER",
		"GITHUB_LIST_STARRED_REPOSITORIES_FOR_USER",
		"GITHUB_LIST_SUBSCRIPTIONS_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_SUBSCRIPTIONS_FOR_THE_AUTHENTICATED_USER_STUBBED",
		"GITHUB_LIST_USER_PROJECTS",
	} {
		if c := githubTool(name, true).Class(); c != ClassRead {
			t.Errorf("%s: %s, want read", name, c)
		}
	}
	if c := Classify(githubTool("GITHUB_CREATE_A_PROJECT_CARD", false).classedTool()); c == ClassMoney {
		t.Errorf("GITHUB_CREATE_A_PROJECT_CARD: money by its rules; a project card is no payment card")
	}
}

// A read that answers people (a profile, the signed-in person's own, emails,
// followers, social accounts, a search of users, who's blocked, who can push
// to a protected branch) keeps its raise through its own reviewed held row,
// and an invitation read keeps it through its word. Every such served GitHub
// read is pinned here.
func TestGitHubsReadsOfPeopleStayRaised(t *testing.T) {
	for _, name := range []string{
		"GITHUB_GET_A_USER",
		"GITHUB_GET_CONTEXTUAL_INFORMATION_FOR_A_USER",
		"GITHUB_GET_THE_AUTHENTICATED_USER",
		"GITHUB_GET_USERS_WITH_ACCESS_TO_THE_PROTECTED_BRANCH",
		"GITHUB_GET_USER_BY_ID",
		"GITHUB_LIST_EMAIL_ADDRESSES_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_FOLLOWERS_OF_A_USER",
		"GITHUB_LIST_FOLLOWERS_OF_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_FOLLOWING_FOR_USER",
		"GITHUB_LIST_PUBLIC_EMAILS_FOR_AUTH_USER",
		"GITHUB_LIST_SOCIAL_ACCOUNTS_FOR_A_USER",
		"GITHUB_LIST_SOCIAL_ACCOUNTS_FOR_THE_AUTHENTICATED_USER",
		"GITHUB_LIST_THE_PEOPLE_A_USER_FOLLOWS",
		"GITHUB_LIST_THE_PEOPLE_THE_AUTHENTICATED_USER_FOLLOWS",
		"GITHUB_LIST_USERS",
		"GITHUB_LIST_USERS_BLOCKED_BY_AN_ORGANIZATION",
		"GITHUB_LIST_USERS_BLOCKED_BY_THE_AUTHENTICATED_USER",
		"GITHUB_SEARCH_USERS",
		"GITHUB_LIST_REPO_INVITATIONS_FOR_AUTH_USER",
		"GITHUB_LIST_TEAM_MEMBERS",
		"GITHUB_GET_TEAM_MEMBERSHIP_FOR_A_USER",
		"GITHUB_CHECK_IF_USER_IS_REPOSITORY_COLLABORATOR",
		"GITHUB_LIST_AUTHENTICATED_USER_SSH_KEYS",
	} {
		if c := githubTool(name, true).Class(); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
}

// GitHub's table holds its two noun rows: user on reads, card on every tool.
func TestGitHubTableNamesUserAndCard(t *testing.T) {
	raw, err := fs.ReadFile(classFiles, "classes/github.json")
	if err != nil {
		t.Fatal(err)
	}
	var tb struct {
		Nouns []map[string]string `json:"nouns"`
	}
	if err := json.Unmarshal(raw, &tb); err != nil {
		t.Fatal(err)
	}
	on := map[string]string{}
	for _, n := range tb.Nouns {
		on[n["noun"]] = n["on"]
		if !strings.HasPrefix(n["reference"], "https://docs.github.com/en/rest/") {
			t.Errorf("noun %q: reference %q isn't GitHub's own", n["noun"], n["reference"])
		}
	}
	if len(on) != 2 || on["user"] != "reads" || on["card"] != "all" {
		t.Errorf("github's nouns: %v, want user on reads and card on all", on)
	}
}
