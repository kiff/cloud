package gateway

import "testing"

// heldUnknownReads answer no token, no file and no link that opens without the
// app's sign-in: Zendesk's macro preview and settings checks, Dropbox's batch
// job checks and search (metadata only), and Ashby's info reads, whose files
// come as handles that only file.info turns into URLs. Their names have no
// verb a rule knows, so without a row each is held as unknown and asked on
// every call; held by review, a Card's count answers it.
var heldUnknownReads = map[string][]string{
	"zendesk": {
		"ZENDESK_APPLY_ZENDESK_MACRO", "ZENDESK_AUTOCOMPLETE_PROBLEMS",
		"ZENDESK_CHECK_HOST_MAPPING_VALIDITY_FOR_EXISTING_BRAND", "ZENDESK_DETECT_BEST_LOCALE",
		"ZENDESK_VERIFY_SUBDOMAIN_AVAILABILITY",
	},
	"dropbox": {
		"DROPBOX_CHECK_COPY_BATCH", "DROPBOX_CHECK_DELETE_BATCH", "DROPBOX_CHECK_FOLDER_BATCH",
		"DROPBOX_CHECK_MOVE_BATCH", "DROPBOX_CHECK_UPLOAD_BATCH", "DROPBOX_FILES_SEARCH",
	},
	"ashby": {
		"ASHBY_INFO_INTERVIEW_BRIEFING", "ASHBY_INFO_PROJECT", "ASHBY_INFO_SEQUENCE",
		"ASHBY_INFO_SEQUENCE_TEMPLATE", "ASHBY_INFO_TAKE_HOME_ASSIGNMENT",
	},
}

func TestEachHeldUnknownReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	want := map[string]int{"zendesk": 5, "dropbox": 6, "ashby": 5}
	for app, names := range heldUnknownReads {
		if len(names) != want[app] {
			t.Errorf("%s: %d held reads, want %d", app, len(names), want[app])
		}
		for _, n := range names {
			tool := Tool{Name: n, VendorTool: n, App: app, ReadOnly: true, Universal: true}
			if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
				t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
			}
			if got := tool.HandsOutCalls(); got != HandsOutNone {
				t.Errorf("%s: hands out on %q calls, want none", n, got)
			}
			tool.ReadOnly = false
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s unmarked: %s, want irreversible", n, c)
			}
		}
	}
}
