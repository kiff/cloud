package gateway

import "testing"

// ClickUp's task read answers its attachments with links that open the file
// with no sign-in for whoever holds them (Private Attachment Links is off by
// default), as Asana's and Wrike's attachment links do; and its OAuth token
// endpoint answers an access token. Each read hands out access, so each asks
// on every call, marked read-only or not. Its task list and its comments
// carry no such link, and stay as the rules class them.
func TestClickUpReadsThatHandOutAccessAskEveryCall(t *testing.T) {
	for _, r := range []struct{ name, handsOut string }{
		{"CLICKUP_GET_TASK", HandsOutLink},
		{"CLICKUP_GET_ACCESS_TOKEN", HandsOutCredential},
	} {
		for _, ro := range []bool{true, false} {
			tool := appTool("clickup", r.name, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", r.name, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", r.name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("clickup", r.name); !ok || tt.handsOut != r.handsOut {
			t.Errorf("%s: hands_out %q, want %q", r.name, tt.handsOut, r.handsOut)
		}
	}
	for _, name := range []string{"CLICKUP_GET_TASKS", "CLICKUP_GET_TASK_COMMENTS"} {
		if _, ok := tableEntry("clickup", name); ok {
			t.Errorf("%s: has a row, want the rules' class", name)
		}
		if got := appTool("clickup", name, true).HandsOutCalls(); got == HandsOutEvery {
			t.Errorf("%s: hands out on every call, want a plain read", name)
		}
	}
}
