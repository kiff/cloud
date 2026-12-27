package contract

import "testing"

// Invariant: a call says nobody it goes to only where somebody read the tool field by field and the call has nothing but the message's words and files
// Category: authority
func TestACallThatNamesNobody(t *testing.T) {
	for name, c := range map[string]struct {
		tool string
		sets []string
		want bool
	}{
		"its words":           {"OUTLOOK_SEND_EMAIL", []string{"subject", "body", "is_html", "attachment"}, true},
		"in small letters":    {"gmail_send_email", []string{"subject", "body"}, true},
		"a recipient":         {"OUTLOOK_SEND_EMAIL", []string{"subject", "to"}, false},
		"a copy":              {"OUTLOOK_SEND_EMAIL", []string{"cc_emails"}, false},
		"a hidden copy":       {"GMAIL_SEND_EMAIL", []string{"bcc"}, false},
		"a sender":            {"GMAIL_SEND_EMAIL", []string{"from_email"}, false},
		"a thread":            {"GMAIL_REPLY_TO_THREAD", []string{"thread_id"}, false},
		"a mailbox":           {"OUTLOOK_SEND_EMAIL", []string{"user_id"}, false},
		"a field nobody read": {"OUTLOOK_SEND_EMAIL", []string{"reply_to"}, false},
		"no name":             {"OUTLOOK_SEND_EMAIL", []string{""}, false},
		"a draft":             {"OUTLOOK_CREATE_DRAFT", []string{"subject"}, false},
		"a draft sent by id":  {"OUTLOOK_SEND_DRAFT", []string{"message_id"}, false},
		"a tool nobody read":  {"SLACK_SEND_MESSAGE", []string{"text"}, false},
	} {
		if got := MailSaysOnly(c.tool, c.sets); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	eleven := make([]string, MostReached+1)
	for i := range eleven {
		eleven[i] = "ana@shop.example"
	}
	for name, c := range map[string]struct {
		only []string
		ok   bool
	}{"none": {nil, true}, "one": {[]string{"ana@shop.example"}, true}, "a name beside it": {[]string{"Ana <ana@shop.example>"}, false}, "two in one": {[]string{"ana@shop.example, eve@shop.example"}, false},
		"nobody": {[]string{""}, false}, "too many": {eleven, false}} {
		if got := ReachesFault(c.only) == ""; got != c.ok {
			t.Errorf("%s: taken %v, want %v", name, got, c.ok)
		}
	}
}
