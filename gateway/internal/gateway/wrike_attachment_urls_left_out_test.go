package gateway

import "testing"

// A Wrike attachment read that doesn't ask for URLs answers no link: it stays
// a read a Card's count answers. One that asks for them in text ("true", "1" or
// "yes", in any case, as a relay can send it) hands out the link and asks every
// call, as a flag does.
func TestAWrikeAttachmentReadWithoutURLsStaysARead(t *testing.T) {
	for _, slug := range []string{"WRIKE_GET_TASKS_ATTACHMENTS", "WRIKE_GET_FOLDERS_ATTACHMENTS", "WRIKE_LIST_ATTACHMENTS"} {
		tool := realTool{"wrike", slug, "lists attachments"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{"taskId": "IEAAAAAA"})
		if err != nil {
			t.Fatal(err)
		}
		if asksEveryCall(p) || p[ClassParam] != string(ClassRead) {
			t.Errorf("%s without withUrls: %s=%v %s=%v, want a plain read", slug, ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam])
		}
		for _, said := range []string{"true", "1", "yes", "Yes"} {
			p, err = tool.params(map[string]any{"withUrls": said})
			if err != nil {
				t.Fatal(err)
			}
			if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
				t.Errorf("%s with withUrls %q: a Card's count answers it", slug, said)
			}
		}
	}
}
