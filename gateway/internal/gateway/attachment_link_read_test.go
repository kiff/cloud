package gateway

import "testing"

// Asana's attachment reads answer download_url, a signed storage link "only
// valid for two minutes from the time of retrieval"; monday.com's asset read
// answers public_url, which lets "users without a monday.com user profile"
// see the file for an hour; and Airtable's attachment read answers download
// URLs that "can be opened in a browser without Airtable access" for a couple
// of hours. Each read hands out a file to whoever holds the link, with no
// sign-in, as Wrike's attachment URL does, so each asks on every call.
func TestAnAttachmentLinkReadAsksEveryCall(t *testing.T) {
	for _, c := range [][2]string{
		{"asana", "ASANA_GET_ATTACHMENT"},
		{"asana", "ASANA_GET_TASK_ATTACHMENTS"},
		{"monday", "MONDAY_GET_ASSETS"},
		{"airtable", "AIRTABLE_GET_ATTACHMENT_INFO"},
	} {
		tool := realTool{c[0], c[1], "answers a no-sign-in download link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", c[1], ClassParam, p[ClassParam])
		}
	}
}
