package gateway

import "testing"

// monday.com's reads whose names have no verb a rule knows: none answers a
// token, a secret or a link the vendor makes that opens with no sign-in (an
// item's file column answers its asset id and the file's address behind the
// account's sign-in, never Asset.public_url). Without a row each is held as
// unknown and asked on every call; held by review, a Card's count answers it.
var mondayHeldReads = []string{
	"MONDAY_ACCOUNT_TRIGGER_STATISTICS", "MONDAY_AGGREGATE_DATA", "MONDAY_APP_SUBSCRIPTION",
	"MONDAY_AUDIT_LOGS", "MONDAY_BLOCKS", "MONDAY_BOARDS", "MONDAY_COLUMNS", "MONDAY_CONNECTIONS",
	"MONDAY_CONNECTION_BOARD_IDS", "MONDAY_DOCS", "MONDAY_ITEMS_PAGE", "MONDAY_MUTE_BOARD_SETTINGS",
	"MONDAY_TIMELINE", "MONDAY_TIMELINE_ITEM",
}

func TestEachHeldMondayReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(mondayHeldReads) != 14 {
		t.Fatalf("%d held reads, want 14", len(mondayHeldReads))
	}
	for _, n := range mondayHeldReads {
		tool := Tool{Name: n, VendorTool: n, App: "monday", ReadOnly: true, Universal: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", n, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", n, got)
		}
		unmarked := Tool{Name: n, VendorTool: n, App: "monday", Universal: true}
		if c, _ := unmarked.ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", n, c)
		}
	}
}
