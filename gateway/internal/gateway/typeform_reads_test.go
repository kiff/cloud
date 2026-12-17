package gateway

import "testing"

// Typeform's webhook reads answer each webhook with its signing secret, as
// Cal.com's do, and its response-files read answers a staged zip of every
// file respondents uploaded, behind a link that opens with no sign-in. Each
// read hands out access, so each asks on every call, marked read-only or not.
// A form's responses answer file links that need Typeform's own sign-in, and
// stay as the rules class them.
func TestTypeformReadsThatHandOutAccessAskEveryCall(t *testing.T) {
	for _, r := range []struct{ name, handsOut string }{
		{"TYPEFORM_GET_WEBHOOK", HandsOutCredential},
		{"TYPEFORM_LIST_WEBHOOKS", HandsOutCredential},
		{"TYPEFORM_GET_ALL_RESPONSE_FILES", HandsOutLink},
	} {
		for _, ro := range []bool{true, false} {
			tool := appTool("typeform", r.name, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", r.name, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", r.name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("typeform", r.name); !ok || tt.handsOut != r.handsOut {
			t.Errorf("%s: hands_out %q, want %q", r.name, tt.handsOut, r.handsOut)
		}
	}
	if _, ok := tableEntry("typeform", "TYPEFORM_GET_FORM_RESPONSES"); ok {
		t.Errorf("TYPEFORM_GET_FORM_RESPONSES: has a row, want the rules' class")
	}
	if got := appTool("typeform", "TYPEFORM_GET_FORM_RESPONSES", true).HandsOutCalls(); got == HandsOutEvery {
		t.Errorf("TYPEFORM_GET_FORM_RESPONSES: hands out on every call, want a plain read")
	}
}
