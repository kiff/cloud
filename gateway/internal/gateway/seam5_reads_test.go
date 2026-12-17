package gateway

import "testing"

// seam5HeldReads answer no token, no file and no link that opens without the
// app's sign-in: Jira's expression and JQL checks and changelogs, a workbook
// table's cells, a Sheets column's aggregate, Cal.com's calendar checks,
// Sentry's notification actions, and Dynamics 365's leads and invoice. Their
// names have no verb a rule knows, so without a row each is held as unknown
// and asked on every call; held by review, a Card's count answers it.
var seam5HeldReads = map[string][]string{
	"jira": {
		"JIRA_ANALYSE_EXPRESSION", "JIRA_BULK_FETCH_ISSUE_CHANGELOGS",
		"JIRA_EVALUATE_JIRA_EXPRESSION", "JIRA_PARSE_JQL_QUERIES",
	},
	"one-drive":   {"ONE_DRIVE_INSPECT_WORKBOOK_TABLE"},
	"googlesuper": {"GOOGLESUPER_AGGREGATE_COLUMN_DATA"},
	"cal":         {"CAL_CHECK_CALENDAR_VERSION2", "CAL_CHECK_ICS_FEED_CALENDAR_ENDPOINT"},
	"sentry":      {"SENTRY_VIEW_ORGANIZATION_NOTIFICATION_ACTIONS"},
	"dynamics365": {
		"DYNAMICS365_DYNAMICSCRM_GET_ALL_LEADS", "DYNAMICS365_DYNAMICSCRM_GET_A_INVOICE",
		"DYNAMICS365_DYNAMICSCRM_GET_A_LEAD",
	},
}

// seam5HandOutReads answer access: Cal.com's calendar connect URL, which
// whoever completes it uses to connect their own calendar as the account's;
// Sentry's project details, whose securityToken the account's servers trust;
// and Sentry's credential check, not shown to leave the token out.
var seam5HandOutReads = []struct{ app, name, handsOut string }{
	{"cal", "CAL_CONNECT_TO_CALENDAR", HandsOutLink},
	{"sentry", "SENTRY_ACCESS_PROJECT_INFORMATION", HandsOutCredential},
	{"sentry", "SENTRY_VALIDATE_CREDENTIAL", HandsOutCredential},
}

func TestEachSeam5HeldReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	n := 0
	for app, names := range seam5HeldReads {
		for _, name := range names {
			n++
			tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Universal: true}
			if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
				t.Errorf("%s: %s by %q, want irreversible from a reviewed row", name, c, by)
			}
			// OneDrive's table has argument rules, so any of its tools may
			// hand out on some calls; none of these hands out on every call.
			if got := tool.HandsOutCalls(); got == HandsOutEvery {
				t.Errorf("%s: hands out on %q calls, want not every call", name, got)
			}
			tool.ReadOnly = false
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s unmarked: %s, want irreversible", name, c)
			}
		}
	}
	if n != 12 {
		t.Errorf("%d held reads, want 12", n)
	}
}

func TestEachSeam5ReadThatHandsOutAccessAsksEveryCall(t *testing.T) {
	for _, c := range seam5HandOutReads {
		for _, ro := range []bool{true, false} {
			tool := Tool{Name: c.name, VendorTool: c.name, App: c.app, ReadOnly: ro, Universal: true}
			if cl, _ := tool.ClassBy(); cl != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", c.name, ro, cl)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", c.name, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry(c.app, c.name); !ok || tt.handsOut != c.handsOut {
			t.Errorf("%s: hands_out %q, want %q", c.name, tt.handsOut, c.handsOut)
		}
	}
}
