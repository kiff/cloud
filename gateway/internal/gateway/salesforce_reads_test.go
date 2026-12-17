package gateway

import "testing"

// salesforceCredentialReads run a query or a report whose fields the caller
// picks. Salesforce's object reference lists query() among ContentDistribution's
// supported calls, and a file delivery answers its public link and the password
// that opens it, so a free SOQL query hands out a credential. The Tooling query
// reaches setup objects not read through one by one, and the reference doesn't
// say ContentDistribution can't go in a report type: where it doesn't settle
// it, the class that asks wins. Each asks every call.
var salesforceCredentialReads = []string{
	"SALESFORCE_RUN_SOQL_QUERY", "SALESFORCE_TOOLING_QUERY",
	"SALESFORCE_RUN_REPORT", "SALESFORCE_RUN_REPORT_ASYNC", "SALESFORCE_RUN_REPORT_WITH_OVERRIDES",
}

// salesforceHeldReads answer no credential and no file link. SOSL can't reach
// ContentDistribution (its supported calls list no search()), a HEAD answers
// headers alone, and test discovery answers test classes and methods. Their
// names have no verb a rule knows, so without a row each is held as unknown
// and asked on every call; held by review, a Card's count answers it.
var salesforceHeldReads = []string{
	"SALESFORCE_PARAMETERIZED_SEARCH", "SALESFORCE_POST_PARAMETERIZED_SEARCH",
	"SALESFORCE_DISCOVER_UNIT_TESTS",
	"SALESFORCE_HEAD_ACTIONS_STANDARD", "SALESFORCE_HEAD_APPMENU_SALESFORCE1",
	"SALESFORCE_HEAD_PROCESS_RULES_S_OBJECT", "SALESFORCE_HEAD_QUICK_ACTIONS",
	"SALESFORCE_HEAD_SOBJECTS_GLOBAL_DESCRIBE_LAYOUTS", "SALESFORCE_HEAD_SOBJECTS_QUICK_ACTION",
	"SALESFORCE_HEAD_SOBJECT_QUICK_ACTION_DEFAULT_VALUES",
}

func salesforceTool(name string, readOnly bool) Tool {
	return Tool{Name: name, VendorTool: name, App: "salesforce", ReadOnly: readOnly, Universal: true}
}

func TestEachSalesforceQueryThatCanReachAFileDeliveryAsksEveryCall(t *testing.T) {
	if len(salesforceCredentialReads) != 5 {
		t.Fatalf("%d credential reads, want 5", len(salesforceCredentialReads))
	}
	for _, n := range salesforceCredentialReads {
		for _, ro := range []bool{true, false} {
			tool := salesforceTool(n, ro)
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s (read-only %v): %s, want irreversible", n, ro, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s (read-only %v): hands out on %q calls, want %q", n, ro, got, HandsOutEvery)
			}
		}
		if tt, ok := tableEntry("salesforce", n); !ok || tt.handsOut != HandsOutCredential {
			t.Errorf("%s: hands_out %q, want %q", n, tt.handsOut, HandsOutCredential)
		}
	}
}

func TestEachHeldSalesforceReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(salesforceHeldReads) != 10 {
		t.Fatalf("%d held reads, want 10", len(salesforceHeldReads))
	}
	for _, n := range salesforceHeldReads {
		tool := salesforceTool(n, true)
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		if c, _ := salesforceTool(n, false).ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
