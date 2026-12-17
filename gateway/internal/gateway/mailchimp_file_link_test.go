package gateway

import "testing"

// Mailchimp's File Manager answers each stored file with full_size_url, in
// Mailchimp's reference "The url of the full-size file". Its help on sharing
// files says contacts who click that link "will be able to access your file":
// the link opens the account's file with no Mailchimp sign-in. The list
// answers it for every file, the get for one.
func TestAMailchimpStoredFilesListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_LIST_STORED_FILES", "answers each file's link", map[string]any{"count": 10})
}

func TestAMailchimpFileReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_GET_FILE", "answers the file's link", map[string]any{"file_id": "f1"})
}

// Each is held by its own row as a link hand-out, so the answer's link is
// asked for on every call whatever the read-only mark says.
func TestMailchimpStoredFilesAreLinkHandOutRows(t *testing.T) {
	for _, name := range []string{"MAILCHIMP_LIST_STORED_FILES", "MAILCHIMP_GET_FILE"} {
		e, ok := tableEntry("mailchimp", name)
		if !ok {
			t.Errorf("%s: no row in mailchimp.json", name)
			continue
		}
		if e.handsOut != HandsOutLink {
			t.Errorf("%s: hands_out %v, want link", name, e.handsOut)
		}
	}
}
