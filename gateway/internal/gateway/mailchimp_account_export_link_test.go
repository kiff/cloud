package gateway

import "testing"

// Mailchimp's account exports answer download_url, in Mailchimp's own
// reference "the download URL for an export. URLs are only valid for 90 days
// after the export completes": a link to a file of the whole account's
// audiences, campaigns, reports and the rest that opens with no Mailchimp
// sign-in. The list answers it for every export, the info read for one, and
// adding an export answers the same shape, with the link once it's done.
func TestAMailchimpAccountExportListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_LIST_ACCOUNT_EXPORTS", "answers each export's download URL", map[string]any{"count": 10})
}

func TestAMailchimpAccountExportInfoAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_GET_ACCOUNT_EXPORT_INFO", "answers the export's download URL", map[string]any{"export_id": "e1"})
}

func TestAddingAMailchimpAccountExportAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "mailchimp", "MAILCHIMP_ADD_EXPORT", "starts an export whose answer carries its download URL", map[string]any{"include_stages": []any{"audiences"}})
}

// Each of the three is held by its own row as a link hand-out, so the
// answer's link is asked for on every call whatever the read-only mark says.
func TestMailchimpAccountExportsAreLinkHandOutRows(t *testing.T) {
	for _, name := range []string{"MAILCHIMP_LIST_ACCOUNT_EXPORTS", "MAILCHIMP_GET_ACCOUNT_EXPORT_INFO", "MAILCHIMP_ADD_EXPORT"} {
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
