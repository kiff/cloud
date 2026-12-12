package gateway

import "testing"

var slackPlainWrites = []string{
	"SLACK_ADD_REMOTE_FILE", "SLACK_ADD_STAR", "SLACK_CLOSE_DM",
	"SLACK_END_CALL", "SLACK_END_DND", "SLACK_END_SNOOZE",
	"SLACK_JOIN_AN_EXISTING_CONVERSATION", "SLACK_LEAVE_CONVERSATION", "SLACK_LIST_CUSTOM_EMOJIS", "SLACK_OPEN_DM",
	"SLACK_REMOVE_CALL_PARTICIPANTS", "SLACK_REMOVE_REACTION_FROM_ITEM", "SLACK_REMOVE_STAR",
	"SLACK_REVOKE_FILE_PUBLIC_SHARING", "SLACK_SET_DND_DURATION",
	"SLACK_SET_READ_CURSOR_IN_A_CONVERSATION", "SLACK_SET_USER_PRESENCE",
}

var slackbotPlainWrites = []string{
	"SLACKBOT_ADD_REMOTE_FILE", "SLACKBOT_CLOSE_DM",
	"SLACKBOT_END_CALL", "SLACKBOT_JOIN_AN_EXISTING_CONVERSATION", "SLACKBOT_LEAVE_CONVERSATION",
	"SLACKBOT_LIST_CUSTOM_EMOJIS", "SLACKBOT_OPEN_DM", "SLACKBOT_REMOVE_CALL_PARTICIPANTS",
	"SLACKBOT_REMOVE_REACTION_FROM_ITEM", "SLACKBOT_REVOKE_FILE_PUBLIC_SHARING",
	"SLACKBOT_SET_READ_CURSOR_IN_A_CONVERSATION", "SLACKBOT_SET_USER_PRESENCE",
}

func TestTheSlackTablesKeepTheirReview(t *testing.T) {
	checkClassTable(t, "classes/slack.json", "slack", 165, slackPlainWrites,
		map[Class]int{ClassRead: 71, ClassWrite: 17, ClassIrreversible: 57, ClassDelete: 20, ClassMoney: 0})
	checkClassTable(t, "classes/slackbot.json", "slackbot", 105, slackbotPlainWrites,
		map[Class]int{ClassRead: 42, ClassWrite: 12, ClassIrreversible: 37, ClassDelete: 14, ClassMoney: 0})
}

// Slack tools the table decides, served the way the managed route serves them.
func TestSlackTablesClassWhatEachCallDoes(t *testing.T) {
	for _, tc := range []struct {
		app, name string
		want      Class
		why       string
	}{
		{"slack", "SLACK_SEND_MESSAGE", ClassIrreversible, "posts to a channel"},
		{"slack", "SLACK_ADD_REACTION_TO_AN_ITEM", ClassIrreversible, "shows to everyone and notifies the author"},
		{"slack", "SLACK_UPLOAD_OR_CREATE_A_FILE_IN_SLACK", ClassIrreversible, "shares a file into channels"},
		{"slack", "SLACK_SET_CANVAS_ACCESS", ClassIrreversible, "sets who may read or edit"},
		{"slack", "SLACK_SET_WORKSPACE_OWNER", ClassIrreversible, "makes someone the owner"},
		{"slack", "SLACK_EDIT_CANVAS", ClassDelete, "can replace what the canvas says"},
		{"slack", "SLACK_CONVERT_CHANNEL_TO_PRIVATE", ClassDelete, "non-members lose the channel"},
		{"slack", "SLACK_DELETES_A_MESSAGE_FROM_A_CHAT", ClassDelete, "deletes a message"},
		{"slack", "SLACK_RENAME_CONVERSATION", ClassIrreversible, "renames a channel, with a notice to its members"},
		{"slack", "SLACK_SET_WORKSPACE_DESCRIPTION", ClassIrreversible, "everyone in the workspace reads it"},
		{"slack", "SLACK_ADD_STAR", ClassWrite, "stars an item for this person only"},
		{"slack", "SLACK_PIN_ITEM", ClassIrreversible, "pins for the channel, with a notice"},
		{"slack", "SLACK_RESERVE_FILE_UPLOAD", ClassIrreversible, "hands out an upload link"},
		{"slack", "SLACK_ADD_CALL_PARTICIPANTS", ClassIrreversible, "an outside participant's name and link show in the channel"},
		{"slackbot", "SLACKBOT_ENABLE_USER_GROUP", ClassIrreversible, "a mention reaches each member again"},
		{"slackbot", "SLACKBOT_UPDATES_A_MESSAGE", ClassIrreversible, "changes a message people have read"},
		{"slackbot", "SLACKBOT_SET_LIST_ACCESS", ClassIrreversible, "sets who may read or edit"},
		{"slackbot", "SLACKBOT_DELETE_LIST_ITEM", ClassDelete, "deletes a list item"},
		{"slackbot", "SLACKBOT_UPDATE_LIST_ITEM", ClassIrreversible, "everyone the list is shared with reads it"},
		{"slackbot", "SLACKBOT_ADD_REMOTE_FILE", ClassWrite, "records a file shared with no one yet"},
	} {
		tool := realTool{tc.app, tc.name, tc.why}.managed()
		if c, by := tool.ClassBy(); c != tc.want || by != "" {
			t.Errorf("%s (%s): %s by %q, want %s from the table", tc.name, tc.why, c, by, tc.want)
		}
	}
	// A plain row can't open a verb no rule knows: it still asks as unknown.
	if c, by := (realTool{"slack", "SLACK_END_DND", "ends do-not-disturb"}).managed().ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("SLACK_END_DND: %s by %q, want irreversible by %q", c, by, ClassByUnknown)
	}
	// A write the table doesn't list stays unproved, and asks.
	if c, by := (realTool{"slack", "SLACK_UPDATE_SOMETHING_NEW", "no row"}).managed().ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("SLACK_UPDATE_SOMETHING_NEW: %s by %q, want irreversible by %q", c, by, ClassByUnproved)
	}
}
