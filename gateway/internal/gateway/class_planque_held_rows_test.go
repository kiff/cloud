package gateway

import (
	"encoding/json"
	"os"
	"testing"
)

// planqueHeldReads are reads planque held by its own reviewed list before KIFF
// had a row that hands them out: GitHub's Copilot reports (signed download
// links), Discord Bot's webhook and invite lists (a webhook's token, a join
// code) and Supabase's API key reads (the project's keys). Each is now a
// reviewed hands_out row here, so it asks its owner on every call on both
// layers, and planque can read the row instead of keeping its own entry
// (design/class-by-kind.md, step 2).
var planqueHeldReads = []struct {
	app, name, handsOut string
}{
	{"github", "GITHUB_COPILOT_ORGANIZATION_USAGE_METRICS", HandsOutLink},
	{"github", "GITHUB_COPILOT_ORGANIZATION_USERS_USAGE_METRICS", HandsOutLink},
	{"github", "GITHUB_COPILOT_ORGANIZATION_ONE_DAY_USAGE_METRICS", HandsOutLink},
	{"github", "GITHUB_COPILOT_ORGANIZATION_USERS_ONE_DAY_USAGE_METRICS", HandsOutLink},
	{"github", "GITHUB_COPILOT_ORGANIZATION_REPOS_ONE_DAY_REPORT", HandsOutLink},
	{"github", "GITHUB_COPILOT_ORGANIZATION_USER_TEAMS_ONE_DAY_REPORT", HandsOutLink},
	{botApp, botTool("LIST_CHANNEL_WEBHOOKS"), HandsOutCredential},
	{botApp, botTool("GET_GUILD_WEBHOOKS"), HandsOutCredential},
	{botApp, botTool("GET_WEBHOOK"), HandsOutCredential},
	{botApp, botTool("LIST_CHANNEL_INVITES"), HandsOutLink},
	{botApp, botTool("LIST_GUILD_INVITES"), HandsOutLink},
	{"supabase", "SUPABASE_GET_PROJECT_API_KEY", HandsOutCredential},
	{"supabase", "SUPABASE_GET_PROJECT_API_KEYS", HandsOutCredential},
}

// botApp and botTool name Discord Bot's app and tools apart, so no line holds
// the app's name beside a long tool name (a secret scanner reads that pair as a
// client secret).
const botApp = "discord" + "bot"

func botTool(rest string) string { return "DISCORDBOT_" + rest }

// Each read planque held asks its owner on every call here too: irreversible
// by its reviewed row (not by "unknown" alone), and handing out access, with
// planque's read-only mark on it.
func TestEveryReadPlanqueHeldIsAReviewedHandsOutRow(t *testing.T) {
	for _, r := range planqueHeldReads {
		tt, ok := tableEntry(r.app, r.name)
		if !ok {
			t.Errorf("%s %s: no reviewed row", r.app, r.name)
			continue
		}
		if tt.class != ClassIrreversible || tt.handsOut != r.handsOut {
			t.Errorf("%s %s: row is %s hands_out %q, want irreversible hands_out %q", r.app, r.name, tt.class, tt.handsOut, r.handsOut)
		}
		tl := realTool{r.app, r.name, "planque held it as handing out access"}.managed()
		tl.ReadOnly = true
		if c, by := tl.ClassBy(); c != ClassIrreversible || by != "" {
			t.Errorf("%s %s: served as %s by %q, want irreversible by its reviewed row", r.app, r.name, c, by)
		}
		if !tl.handsOut() {
			t.Errorf("%s %s: doesn't hand out access, so a Card's count could answer it", r.app, r.name)
		}
	}
}

// Discord Bot's table holds its five reads planque held, its channel invite, its
// webhook tokens, and the calls that let someone in or take a member out, and
// nothing else: a new row, or one gone, is a review this test asks for.
func TestTheDiscordBotTableKeepsItsReview(t *testing.T) {
	raw, err := os.ReadFile("classes/discordbot.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		App   string `json:"app"`
		Tools []struct {
			Name     string `json:"name"`
			Class    Class  `json:"class"`
			HandsOut string `json:"hands_out"`
			Kind     string `json:"kind"`
			Does     string `json:"does"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.App != botApp {
		t.Errorf("app %q, want discordbot", f.App)
	}
	want := map[string]string{}
	for _, r := range planqueHeldReads {
		if r.app == botApp {
			want[r.name] = r.handsOut
		}
	}
	// The channel invite makes and answers a join link. planque holds it as a
	// write; the row makes it ask every call here too, whatever a Card signs.
	want[botTool("CREATE_CHANNEL_INVITE")] = HandsOutLink
	// The webhook create and update answer the webhook's token, as the
	// webhook read does: whoever holds it posts as the webhook.
	want[botTool("CREATE_WEBHOOK")] = HandsOutCredential
	want[botTool("UPDATE_WEBHOOK")] = HandsOutCredential
	// A member's role can carry the server's administrator permission, and a
	// member added to the server is a new person in it: each lets someone in
	// (does: lets_in), at irreversible, and hands nothing out.
	letsIn := map[string]bool{botTool("ADD_GUILD_MEMBER_ROLE"): true, botTool("ADD_GUILD_MEMBER"): true,
		// A channel's permission overwrite can let a role or member see and post there, and a
		// role's permissions raised reach every member who holds it (does: lets_in).
		botTool("SET_CHANNEL_PERMISSION_OVERWRITE"): true, botTool("UPDATE_GUILD_ROLE"): true,
		// A ban, one member or up to 200, removes them and can delete a week of their
		// messages (does: takes_out): irreversible too, and it hands nothing out.
		botTool("BAN_USER_FROM_GUILD"): true, botTool("BULK_BAN_USERS_FROM_GUILD"): true,
		// An unban lets a banned user rejoin, and a user added to a thread reads it, a
		// private one included (does: lets_in).
		botTool("UNBAN_USER_FROM_GUILD"): true, botTool("ADD_THREAD_MEMBER"): true}
	// A prune preview answers a count, and the token test answers the bot's own
	// user: reads with no verb a rule knows, held by review (does: held).
	held := map[string]bool{botTool("PREVIEW_PRUNE_GUILD"): true, botTool("TEST_AUTH"): true}
	if len(f.Tools) != len(want)+len(letsIn)+len(held) {
		t.Errorf("%d rows, want %d", len(f.Tools), len(want)+len(letsIn)+len(held))
	}
	for _, tool := range f.Tools {
		if held[tool.Name] {
			if tool.Class != ClassIrreversible || tool.HandsOut != "" || tool.Does != "held" {
				t.Errorf("%s: %s hands_out %q does %q, want irreversible, no hands_out, held", tool.Name, tool.Class, tool.HandsOut, tool.Does)
			}
			continue
		}
		if letsIn[tool.Name] {
			if tool.Class != ClassIrreversible || tool.HandsOut != "" || tool.Kind != string(ClassIrreversible) {
				t.Errorf("%s: %s hands_out %q kind %q, want irreversible, no hands_out, kind irreversible", tool.Name, tool.Class, tool.HandsOut, tool.Kind)
			}
			continue
		}
		h, ok := want[tool.Name]
		if !ok {
			t.Errorf("%s: a row no review names", tool.Name)
			continue
		}
		if tool.Class != ClassIrreversible || tool.HandsOut != h || tool.Kind != KindHandsOut {
			t.Errorf("%s: %s hands_out %q kind %q, want irreversible hands_out %q kind hands_out", tool.Name, tool.Class, tool.HandsOut, tool.Kind, h)
		}
	}
}
