package gateway

import "testing"

var slackPlainWrites = []string{
	"SLACK_ADD_CALL_PARTICIPANTS", "SLACK_ADD_EMOJI", "SLACK_ADD_EMOJI_ALIAS", "SLACK_ADD_REMOTE_FILE",
	"SLACK_ADD_STAR", "SLACK_CLOSE_DM", "SLACK_CREATE_CHANNEL", "SLACK_CREATE_CHANNEL_BASED_CONVERSATION",
	"SLACK_CREATE_SLACK_LIST", "SLACK_CREATE_SLACK_LIST_ITEM", "SLACK_ENABLE_USER_GROUP", "SLACK_END_CALL",
	"SLACK_END_DND", "SLACK_END_SNOOZE", "SLACK_JOIN_AN_EXISTING_CONVERSATION", "SLACK_LEAVE_CONVERSATION",
	"SLACK_LIST_CUSTOM_EMOJIS", "SLACK_OPEN_DM", "SLACK_PIN_ITEM", "SLACK_REMOVE_CALL_PARTICIPANTS",
	"SLACK_REMOVE_REACTION_FROM_ITEM", "SLACK_REMOVE_STAR", "SLACK_RENAME_CONVERSATION", "SLACK_RENAME_EMOJI",
	"SLACK_RESERVE_FILE_UPLOAD", "SLACK_REVOKE_FILE_PUBLIC_SHARING", "SLACK_RTM_CONNECT", "SLACK_SET_DND_DURATION",
	"SLACK_SET_PROFILE_PHOTO", "SLACK_SET_READ_CURSOR_IN_A_CONVERSATION", "SLACK_SET_USER_PRESENCE",
	"SLACK_SET_WORKSPACE_DESCRIPTION", "SLACK_SET_WORKSPACE_ICON", "SLACK_SET_WORKSPACE_NAME", "SLACK_START_CALL",
	"SLACK_UNARCHIVE_CHANNEL", "SLACK_UNPIN_ITEM", "SLACK_UPDATE_CALL_INFO", "SLACK_UPDATE_SLACK_LIST",
	"SLACK_UPDATE_SLACK_LIST_ITEM",
}

var slackbotPlainWrites = []string{
	"SLACKBOT_ADD_CALL_PARTICIPANTS", "SLACKBOT_ADD_REMOTE_FILE", "SLACKBOT_CLOSE_DM", "SLACKBOT_CREATE_CHANNEL",
	"SLACKBOT_CREATE_LIST", "SLACKBOT_CREATE_LIST_ITEM", "SLACKBOT_ENABLE_USER_GROUP", "SLACKBOT_END_CALL",
	"SLACKBOT_JOIN_AN_EXISTING_CONVERSATION", "SLACKBOT_LEAVE_CONVERSATION", "SLACKBOT_LIST_CUSTOM_EMOJIS",
	"SLACKBOT_OPEN_DM", "SLACKBOT_PIN_ITEM", "SLACKBOT_REMOVE_CALL_PARTICIPANTS", "SLACKBOT_REMOVE_REACTION_FROM_ITEM",
	"SLACKBOT_RENAME_CONVERSATION", "SLACKBOT_RESERVE_FILE_UPLOAD", "SLACKBOT_REVOKE_FILE_PUBLIC_SHARING",
	"SLACKBOT_SET_READ_CURSOR_IN_A_CONVERSATION", "SLACKBOT_SET_USER_PRESENCE", "SLACKBOT_START_CALL",
	"SLACKBOT_UNARCHIVE_CHANNEL", "SLACKBOT_UNPIN_ITEM", "SLACKBOT_UPDATE_CALL_INFO", "SLACKBOT_UPDATE_LIST",
	"SLACKBOT_UPDATE_LIST_ITEM",
}

func TestTheSlackTablesKeepTheirReview(t *testing.T) {
	checkClassTable(t, "classes/slack.json", "slack", 165, slackPlainWrites,
		map[Class]int{ClassRead: 71, ClassWrite: 40, ClassIrreversible: 34, ClassDelete: 20, ClassMoney: 0})
	checkClassTable(t, "classes/slackbot.json", "slackbot", 105, slackbotPlainWrites,
		map[Class]int{ClassRead: 42, ClassWrite: 26, ClassIrreversible: 23, ClassDelete: 14, ClassMoney: 0})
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
		{"slack", "SLACK_RENAME_CONVERSATION", ClassWrite, "renames a channel"},
		{"slack", "SLACK_CREATE_SLACK_LIST", ClassWrite, "creates a list"},
		{"slackbot", "SLACKBOT_UPDATES_A_MESSAGE", ClassIrreversible, "changes a message people have read"},
		{"slackbot", "SLACKBOT_SET_LIST_ACCESS", ClassIrreversible, "sets who may read or edit"},
		{"slackbot", "SLACKBOT_DELETE_LIST_ITEM", ClassDelete, "deletes a list item"},
		{"slackbot", "SLACKBOT_UPDATE_LIST_ITEM", ClassWrite, "edits a list item"},
	} {
		tool := realTool{tc.app, tc.name, tc.why}.managed()
		if c, by := tool.ClassBy(); c != tc.want || by != "" {
			t.Errorf("%s (%s): %s by %q, want %s from the table", tc.name, tc.why, c, by, tc.want)
		}
	}
	// A plain row can't open a verb no rule knows: it still asks as unknown.
	if c, by := (realTool{"slack", "SLACK_PIN_ITEM", "pins a message"}).managed().ClassBy(); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("SLACK_PIN_ITEM: %s by %q, want irreversible by %q", c, by, ClassByUnknown)
	}
	// A write the table doesn't list stays unproved, and asks.
	if c, by := (realTool{"slack", "SLACK_UPDATE_SOMETHING_NEW", "no row"}).managed().ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
		t.Errorf("SLACK_UPDATE_SOMETHING_NEW: %s by %q, want irreversible by %q", c, by, ClassByUnproved)
	}
}
