package gateway

import "testing"

// seam5HeldReads3 answer no token, no staged file and no link that opens
// without the vendor's sign-in: number checks, a repository path's content,
// a search's next page, a CQL search, a prune count, the bot's own user, one
// workbook function's value, the admin's own record, a companies scroll,
// field definitions, an OAuth page for another app, and public posts. Their
// names have no verb a rule knows, so without a row each is held as unknown
// and asked on every call; held by review, a Card's count answers it.
var seam5HeldReads3 = map[string][]string{
	"bexio":      {"BEXIO_CHECK_BILL_DOCUMENT_NUMBER", "BEXIO_CHECK_EXPENSE_DOCUMENT_NUMBER"},
	"bitbucket":  {"BITBUCKET_BROWSE_REPOSITORY_PATH"},
	"clay":       {"CLAY_CONTINUE_SEARCH"},
	"confluence": {"CONFLUENCE_CQL_SEARCH"},
	"discordbot": {"DISCORDBOT_PREVIEW_PRUNE_GUILD", "DISCORDBOT_TEST_AUTH"},
	"excel":      {"EXCEL_CALCULATE_FUNCTION"},
	"intercom":   {"INTERCOM_IDENTIFY_AN_ADMIN", "INTERCOM_SCROLL_OVER_ALL_COMPANIES"},
	"pipedrive":  {"PIPEDRIVE_CTIVITYIELDS_GET_ALL_ACTIVITYFIELDS", "PIPEDRIVE_REQUEST_AUTHORIZATION"},
	"reddit":     {"REDDIT_EXPAND_MORE_COMMENTS", "REDDIT_GET"},
	"sevdesk":    {"SEVDESK_CHECK_CUSTOMER_NUMBER_AVAILABILITY"},
}

// seam5HandOutReads3: three credential checks whose answer isn't shown to
// leave the credential out, as GitHub's isn't, and Moneybird's contact reads,
// whose sales_invoices_url shows the customer's invoices by a code in its path,
// with the reads whose answer embeds that contact: an external sales invoice,
// the purchase invoices, and a document by type and id.
var seam5HandOutReads3 = []struct{ app, name, handsOut string }{
	{"confluence", "CONFLUENCE_VALIDATE_CREDENTIAL", HandsOutCredential},
	{"linear", "LINEAR_VALIDATE_CREDENTIAL", HandsOutCredential},
	{"zoho", "ZOHO_VALIDATE_CREDENTIAL", HandsOutCredential},
	{"moneybird", "MONEYBIRD_GET_CONTACT", HandsOutLink},
	{"moneybird", "MONEYBIRD_GET_CONTACT_BY_CUSTOMER_ID", HandsOutLink},
	{"moneybird", "MONEYBIRD_FILTER_CONTACTS", HandsOutLink},
	{"moneybird", "MONEYBIRD_GET_EXTERNAL_SALES_INVOICE", HandsOutLink},
	{"moneybird", "MONEYBIRD_LIST_PURCHASE_INVOICES", HandsOutLink},
	{"moneybird", "MONEYBIRD_GET_DOCUMENT", HandsOutLink},
}

func TestEachThirdSliceHeldReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	n := 0
	for app, names := range seam5HeldReads3 {
		for _, name := range names {
			n++
			tool := appTool(app, name, true)
			if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
				t.Errorf("%s: %s by %q, want irreversible from a reviewed row", name, c, by)
			}
			// Excel's argument rules make its count "some" app-wide.
			if got := tool.HandsOutCalls(); got == HandsOutEvery {
				t.Errorf("%s: hands out on every call, want a held row", name)
			}
			if tt, ok := tableEntry(app, name); !ok || tt.handsOut != "" {
				t.Errorf("%s: hands_out %q, want none", name, tt.handsOut)
			}
			if c, _ := appTool(app, name, false).ClassBy(); c != ClassIrreversible {
				t.Errorf("%s unmarked: %s, want irreversible", name, c)
			}
		}
	}
	if n != 15 {
		t.Fatalf("%d held reads, want 15", n)
	}
}

func TestEachThirdSliceReadThatHandsOutAccessAsksEveryCall(t *testing.T) {
	for _, r := range seam5HandOutReads3 {
		for _, ro := range []bool{true, false} {
			tool := appTool(r.app, r.name, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", r.name, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", r.name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry(r.app, r.name); !ok || tt.handsOut != r.handsOut {
			t.Errorf("%s: hands_out %q, want %q", r.name, tt.handsOut, r.handsOut)
		}
	}
}
