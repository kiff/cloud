package gateway

import "testing"

// Wrike's task, folder and account-wide attachment reads take withUrls: "Get
// attachment URLs. The link for attachment from Wrike is valid for 24 hours
// from when you make the request." It's the same link the attachment URL read
// answers, which Wrike calls a "Public URL to an attachment": whoever holds it
// opens the file with no sign-in. So a call that asks for the URLs hands them
// out, and asks every call, as the attachment URL read does.
func TestAWrikeAttachmentReadWithURLsAsksEveryCall(t *testing.T) {
	for _, slug := range []string{
		"WRIKE_GET_TASKS_ATTACHMENTS",
		"WRIKE_GET_FOLDERS_ATTACHMENTS",
		"WRIKE_LIST_ATTACHMENTS",
	} {
		tool := realTool{"wrike", slug, "answers attachment URLs that open with no sign-in"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"withUrls": true})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s with withUrls: a Card's count answers it (%s=%v %s=%v)", slug, ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam])
		}
	}
}
