package gateway

import (
	"strings"
	"testing"
)

// The vendors' own servers an owner can register with their own key name their tools their own way, not the
// relay's way, so each server's tools that hand out a link or a key have rows under those names in the app's
// table, and the server's host maps to the app (appHosts). Each such tool then asks its owner on every call, as
// the relay's twin does; the same tool on any other server is left to the rules, since only the host says
// which vendor answers.
var ownerKeyHostTools = map[string][]string{
	"api.githubcopilot.com": {"get_secret_scanning_alert", "list_secret_scanning_alerts", "get_job_logs", "actions_get"},
	"mcp.atlassian.com": {"downloadJiraIssueAttachment", "downloadConfluenceAttachment", "exportConfluenceContent",
		"enableConfluencePublicLink", "getLoomVideoDownloadUrl", "publishLoomObject", "createArtifactsUpload"},
	"mcp.asana.com":    {"get_attachments"},
	"mcp.notion.com":   {"notion-get-file-download-urls", "notion-create-file-upload"},
	"mcp.sentry.dev":   {"get_event_attachment", "find_dsns", "create_dsn", "create_project"},
	"mcp.supabase.com": {"get_publishable_keys"},
	"mcp.monday.com":   {"get_assets", "fetch_file_content", "get_asset_upload_url"},
	"mcp.dropbox.com": {"DownloadLink", "CreateSharedLink", "ListSharedLinks", "GetSharedLinkMetadata",
		"ListFileRequests", "CreateFileRequest"},
	"mcp.figma.com":    {"download_assets", "export_video", "get_comments", "weave_upload_asset", "get_screenshot"},
	"mcp.slack.com":    {"slack_get_file_upload_url"},
	"mcp.calendly.com": {"scheduling_links-create_single_use_scheduling_link", "shares-create_share"},
	"mcp.cal.com":      {"create_cal_event_phone_invite_link", "create_team_invite"},
	"mcp.wrike.com":    {"prepare_attachment", "prefill_requestform"},
}

func ownerKeyHostTool(name, host string, readOnly bool) Tool {
	return Tool{Name: name, UpstreamTool: name, ReadOnly: readOnly, UpstreamURL: "https://" + host + "/"}
}

func TestEachOwnerKeyServersHandOutToolAsksEveryCall(t *testing.T) {
	n := 0
	for host, names := range ownerKeyHostTools {
		for _, name := range names {
			n++
			for _, readOnly := range []bool{true, false} {
				tool := ownerKeyHostTool(name, host, readOnly)
				if !tool.handsOut() || tool.ownerAsk() != OwnerAskEachCall {
					c, by := tool.ClassBy()
					t.Errorf("%s on %s (readOnly %v): hands out %v, ask %q, class %s by %q; want it to ask every call",
						name, host, readOnly, tool.handsOut(), tool.ownerAsk(), c, by)
				}
			}
		}
	}
	if n != 40 {
		t.Fatalf("%d tools, want 40", n)
	}
}

// Only the host says which vendor answers: the same names on a server the map doesn't hold raise nothing by row.
func TestTheSameNamesOnAnotherServerRaiseNothingByRow(t *testing.T) {
	for _, names := range ownerKeyHostTools {
		for _, name := range names {
			tool := ownerKeyHostTool(name, "mcp.example.test", true)
			if tool.raiseApp() != "" {
				t.Errorf("%s on another server answers as %q", name, tool.raiseApp())
			}
			if _, ok := tableEntry(tool.raiseApp(), tool.classedName()); ok {
				t.Errorf("%s on another server matched a row", name)
			}
		}
	}
}

// Every host in the map raises something: each mapped app's table has a hands-out row under a name a relay never
// uses, or the host is only there for its pinned twins (Stripe's).
func TestEveryOwnerKeyHostHasItsServersRows(t *testing.T) {
	for host, app := range appHosts {
		if app == "stripe" {
			continue
		}
		names, ok := ownerKeyHostTools[host]
		if !ok || len(names) == 0 {
			t.Errorf("%s maps to %s, and no test names its server's tools", host, app)
			continue
		}
		for _, name := range names {
			tt, ok := tableEntry(app, name)
			if !ok || tt.handsOut == "" {
				t.Errorf("%s: %s has no hands_out row in %s.json", host, name, app)
			}
			if strings.HasPrefix(name, strings.ToUpper(app)+"_") {
				t.Errorf("%s: %s is a relay's name, not the server's", host, name)
			}
		}
	}
}
