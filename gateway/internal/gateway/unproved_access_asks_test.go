package gateway

import "testing"

// handsOutUnproved are managed writes with no reviewed row, whose call gives
// its caller a bearer link or a credential, or lets it set one: an upload
// URL that takes bytes with no sign-in, a sharing link that can be anonymous,
// a token that registers a runner, a deploy key the caller supplies, a
// database password the caller chooses. Their class is irreversible because
// nothing proves them (unproved), and a Card that opens one and counts
// answers it; whoever holds what it hands out is in, whatever the Card says.
var handsOutUnproved = []realTool{
	{"dropbox", "DROPBOX_GET_TEMPORARY_UPLOAD_LINK", "a link that uploads with no sign-in"},
	{"excel", "EXCEL_CREATE_UPLOAD_SESSION", "an upload URL that needs no sign-in"},
	{"one-drive", "ONE_DRIVE_CREATE_UPLOAD_SESSION", "an upload URL that needs no sign-in"},
	{"one-drive", "ONE_DRIVE_CREATE_UPLOAD_SESSION_BY_PATH", "an upload URL that needs no sign-in"},
	{"microsoft-teams", "MICROSOFT_TEAMS_CREATE_DRIVE_UPLOAD_SESSION", "an upload URL that needs no sign-in"},
	{"one-drive", "ONE_DRIVE_CREATE_LINK", "a sharing link, anonymous by its scope"},
	{"supabase", "SUPABASE_CREATE_SIGNED_UPLOAD_URL", "a signed upload URL"},
	{"github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_AN_ORGANIZATION", "a token that registers a runner"},
	{"github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", "a token that registers a runner"},
	{"github", "GITHUB_CREATE_A_REMOVE_TOKEN_FOR_AN_ORGANIZATION", "a token that removes a runner"},
	{"github", "GITHUB_CREATE_A_REMOVE_TOKEN_FOR_A_REPOSITORY", "a token that removes a runner"},
	{"github", "GITHUB_CREATE_A_DEPLOY_KEY", "lets the caller's key into the repository"},
	{"supabase", "SUPABASE_UPDATE_DATABASE_PASSWORD", "sets a password the caller chose"},
}

// A Card that opens such a write and counts its calls still has every call
// held for its owner: the managed call's parameters to KIFF say so.
func TestAnUnprovedWriteThatHandsOutAccessAsksOnEveryCall(t *testing.T) {
	for _, rt := range handsOutUnproved {
		tool := rt.managed()
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s %s (%s): a Card's count answers it (%s=%v %s=%v %s=%v)", rt.app, rt.name, rt.does,
				ClassParam, p[ClassParam], ClassByParam, p[ClassByParam], OwnerAskParam, p[OwnerAskParam])
		}
	}
}
