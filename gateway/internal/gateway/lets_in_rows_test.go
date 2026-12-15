package gateway

import (
	"encoding/json"
	"io/fs"
	"testing"
)

// Each row that floors a call letting a person in (batches 84 and 87) is a lets_in row at irreversible, as its table
// says: a call's name already floors many of these, so the floor alone wouldn't notice a row lowered or its does dropped.
func TestEachLetsInRowSaysWhatItLetsIn(t *testing.T) {
	rows := []struct{ app, tool string }{
		{"one-drive", "ONE_DRIVE_INVITE_USER_TO_ITEM"},
		{"one-drive", "ONE_DRIVE_GRANT_SHAREPOINT_ITEM_PERMISSION"},
		{"one-drive", "ONE_DRIVE_UPDATE_SHAREPOINT_ITEM_PERMISSION"},
		{"clickup", "CLICKUP_INVITE_USER_TO_WORKSPACE"},
		{"discordbot", "DISCORDBOT_ADD_GUILD_MEMBER"},
		{"dropbox", "DROPBOX_ADD_FILE_MEMBER"},
		{"dropbox", "DROPBOX_ADD_FOLDER_MEMBER_ACTION"},
		{"cal", "CAL_ADD_MEMBER_TO_TEAM_USING_ORG_AND_TEAM_ID"},
		{"cal", "CAL_CREATE_TEAM_MEMBERSHIP_WITH_ROLE"},
		{"microsoft-teams", "MICROSOFT_TEAMS_ADD_TEAM_MEMBER"},
		{"microsoft-teams", "MICROSOFT_TEAMS_ADD_TEAM_MEMBERS_BULK"},
		{"microsoft-teams", "MICROSOFT_TEAMS_ADD_MEMBER_TO_CHANNEL"},
		{"microsoft-teams", "MICROSOFT_TEAMS_ADD_CHAT_MEMBER"},
		{"microsoft-teams", "MICROSOFT_TEAMS_ADD_GROUP_MEMBER"},
		{"asana", "ASANA_ADD_MEMBERS_TO_PROJECT"},
		{"asana", "ASANA_ADD_FOLLOWERS_TO_PROJECT"},
		{"asana", "ASANA_ADD_FOLLOWERS_TO_TASK"},
		{"asana", "ASANA_ADD_FOLLOWERS_TO_GOAL"},
		{"asana", "ASANA_ADD_MEMBERS_FOR_PORTFOLIO"},
		{"asana", "ASANA_ADD_USER_TO_TEAM"},
		{"asana", "ASANA_CREATE_MEMBERSHIP"},
		{"asana", "ASANA_UPDATE_MEMBERSHIP"},
		{"sentry", "SENTRY_ADD_TEAM_MEMBER_IN_ORGANIZATION"},
		{"sentry", "SENTRY_ADD_TEAM_TO_PROJECT"},
		{"sentry", "SENTRY_SWITCH_TEAM_ROLE_FOR_MEMBER"},
		{"sentry", "SENTRY_UPDATE_ORGANIZATION_MEMBER_ROLE"},
		{"zendesk", "ZENDESK_CREATE_GROUP_MEMBERSHIPS"},
		{"freshdesk", "FRESHDESK_CREATE_AGENTS"},
		{"freshdesk", "FRESHDESK_UPDATE_CONTACT_MAKE_AGENT"},
		{"freshdesk", "FRESHDESK_UPDATE_AGENT"},
		{"freshdesk", "FRESHDESK_PATCH_ADMIN_GROUPS_AGENTS"},
		{"freshdesk", "FRESHDESK_UPDATE_ADMIN_GROUP"},
		{"sentry", "SENTRY_UPDATE_USER_EMAIL"},
		{"supabase", "SUPABASE_CREATE_THIRD_PARTY_AUTH_INTEGRATION"},
		{"googledrive", "GOOGLEDRIVE_PATCH_PERMISSION"},
		{"googlesuper", "GOOGLESUPER_PATCH_PERMISSION"},
		{"googlesuper", "GOOGLESUPER_UPDATE_PERMISSION"},
		{"googlesuper", "GOOGLESUPER_CREATE_PERMISSIONS_BATCH"},
		{"one-drive", "ONE_DRIVE_UPDATE_DRIVE_ITEMS_PERMISSIONS"},
		{"salesforce", "SALESFORCE_CREATE_FOLDER_SHARES"},
		{"salesforce", "SALESFORCE_REPLACE_FOLDER_SHARES"},
		{"salesforce", "SALESFORCE_UPDATE_FOLDER_SHARE"},
		{"jira", "JIRA_ADD_USERS_TO_PROJECT_ROLE"},
		{"clickup", "CLICKUP_ADD_GUEST_TO_LIST"},
		{"clickup", "CLICKUP_ADD_GUEST_TO_TASK"},
		{"trello", "TRELLO_UPDATE_BOARDS_PREFS_PERMISSION_LEVEL_BY_ID_BOARD"},
		{"trello", "TRELLO_UPDATE_BOARDS_MEMBERS_BY_ID_BOARD"},
		{"trello", "TRELLO_UPDATE_BOARDS_MEMBERS_BY_ID_BOARD_BY_ID_MEMBER"},
		{"trello", "TRELLO_UPDATE_ORGANIZATIONS_MEMBERS_BY_ID_ORG"},
		{"trello", "TRELLO_UPDATE_ORGANIZATIONS_PREFS_PERMISSION_LEVEL_BY_ID_ORG"},
		{"whatsapp", "WHATSAPP_SHARE_PREVERIFIED_NUMBERS"},
		{"zendesk", "ZENDESK_CREATE_ORGANIZATION_MEMBERSHIPS"},
		{"zendesk", "ZENDESK_CREATE_ORGANIZATION_MEMBERSHIPS_CREATE_MANY"},
		{"zendesk", "ZENDESK_CREATE_USERS_ORGANIZATION_MEMBERSHIPS"},
		{"zendesk", "ZENDESK_CREATE_ZENDESK_USER"},
		{"zendesk", "ZENDESK_CREATE_MANY_USERS"},
		{"zendesk", "ZENDESK_CREATE_OR_UPDATE_USER"},
		{"zendesk", "ZENDESK_CREATE_OR_UPDATE_MANY_USERS"},
		{"zendesk", "ZENDESK_UPDATE_USER"},
		{"zendesk", "ZENDESK_UPDATE_MANY_USERS"},
		{"zendesk", "ZENDESK_UPDATE_USERS_IDENTITY"},
		{"zendesk", "ZENDESK_MERGE_USERS"},
		{"github", "GITHUB_ADD_USER_ACCESS_RESTRICTIONS"},
		{"github", "GITHUB_SET_USER_ACCESS_RESTRICTIONS"},
		{"github", "GITHUB_ADD_TEAM_ACCESS_RESTRICTIONS"},
		{"github", "GITHUB_SET_TEAM_ACCESS_RESTRICTIONS"},
		{"github", "GITHUB_ADD_APP_ACCESS_RESTRICTIONS"},
		{"github", "GITHUB_SET_APP_ACCESS_RESTRICTIONS"},
	}
	tables := map[string]map[string]map[string]any{}
	for _, r := range rows {
		if tables[r.app] == nil {
			b, err := fs.ReadFile(classFiles, "classes/"+r.app+".json")
			if err != nil {
				t.Fatal(err)
			}
			var f struct {
				Tools []map[string]any `json:"tools"`
			}
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
			tables[r.app] = map[string]map[string]any{}
			for _, row := range f.Tools {
				if name, _ := row["name"].(string); name != "" {
					tables[r.app][name] = row
				}
			}
		}
		row, ok := tables[r.app][r.tool]
		if !ok {
			t.Errorf("%s: no row in %s.json", r.tool, r.app)
			continue
		}
		if row["class"] != "irreversible" || row["kind"] != "irreversible" || row["does"] != "lets_in" || row["hands_out"] != nil {
			t.Errorf("%s: class %v kind %v does %v hands_out %v, want irreversible, irreversible, lets_in and none", r.tool, row["class"], row["kind"], row["does"], row["hands_out"])
		}
	}
	if len(rows) != 68 {
		t.Fatalf("%d rows, want batch 84's 14, batch 87's 30, batch 91's 6, batch 92's 1 and batch 93's 17", len(rows))
	}
}
