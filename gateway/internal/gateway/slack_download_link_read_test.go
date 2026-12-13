package gateway

import "testing"

// Slack's and Slackbot's file download reads, in the connection service's own
// words: "Tool to download Slack file content and convert it to a publicly
// accessible URL." Whoever holds that URL opens the file with no Slack
// sign-in. So each asks on every call, by a reviewed row that says it hands out
// a link, not only because no rule knows its verb ("unknown is closed"): an
// unknown class is one an older Card may carry an opening over for.
func TestASlackFileDownloadAsksEveryCallByItsRow(t *testing.T) {
	for _, c := range [][2]string{{"slack", "SLACK_DOWNLOAD_SLACK_FILE"}, {"slackbot", "SLACKBOT_DOWNLOAD_FILE"}} {
		tool := realTool{c[0], c[1], "answers a publicly accessible URL to the file"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"file": "F0000000000"})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall || p[ClassByParam] == ClassByUnknown {
			t.Errorf("%s: not held by a reviewed hands_out row (%s=%v %s=%v %s=%v)", c[1], ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam], ClassByParam, p[ClassByParam])
		}
	}
}
