package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// googleHeldReads are Google reads whose names have no verb a rule knows and
// whose answers carry no token, no key and no link Google makes that opens
// with no sign-in: who can see a calendar, mail settings, Analytics reports
// and public place and route data. Without a row each is held as unknown and
// asked on every call; held by review, a Card's count answers it.
var googleHeldReads = []string{
	"googlecalendar GOOGLECALENDAR_ACL_GET", "googlecalendar GOOGLECALENDAR_ACL_LIST",
	"googlesuper GOOGLESUPER_ACL_GET", "googlesuper GOOGLESUPER_ACL_LIST",
	"googlesuper GOOGLESUPER_SETTINGS_GET_IMAP", "googlesuper GOOGLESUPER_SETTINGS_GET_POP",
	"googlesuper GOOGLESUPER_RUN_REPORT", "googlesuper GOOGLESUPER_RUN_PIVOT_REPORT",
	"googlesuper GOOGLESUPER_BATCH_RUN_REPORTS", "googlesuper GOOGLESUPER_BATCH_RUN_PIVOT_REPORTS",
	"googlesuper GOOGLESUPER_RUN_FUNNEL_REPORT", "googlesuper GOOGLESUPER_RUN_REALTIME_REPORT",
	"googlesuper GOOGLESUPER_QUERY_AUDIENCE_LIST", "googlesuper GOOGLESUPER_CHECK_COMPATIBILITY",
	"googlesuper GOOGLESUPER_VALIDATE_EVENTS",
}

// googleMapsHeldReads are held on google-maps and on googlesuper alike.
var googleMapsHeldReads = []string{
	"AUTOCOMPLETE", "TEXT_SEARCH", "NEARBY_SEARCH", "GEOCODING_API", "GEOCODE_ADDRESS_WITH_QUERY",
	"GEOCODE_DESTINATIONS", "GEOCODE_LOCATION", "GEOCODE_PLACE", "COMPUTE_ROUTE_MATRIX", "GEOLOCATE",
	"GET3D_TILES_ROOT",
}

func googleHeld() []string {
	out := append([]string{}, googleHeldReads...)
	for _, n := range googleMapsHeldReads {
		out = append(out, "google-maps GOOGLE_MAPS_"+n, "googlesuper GOOGLESUPER_"+n)
	}
	return out
}

func TestEachHeldGoogleReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	for _, e := range googleHeld() {
		app, name, _ := strings.Cut(e, " ")
		tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", e, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", e, got)
		}
		unmarked := Tool{Name: name, VendorTool: name, App: app}
		if c, _ := unmarked.ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", e, c)
		}
	}
}

// sheetValueReads read cells only (Google's Sheets API: spreadsheets.values
// get and batchGet are GETs; batchGetByDataFilter is a POST that only reads).
// Each row says which call it is and where Google says so (looks), so each is a
// read on one of planque's grants, whatever its name. AGGREGATE_COLUMN_DATA isn't
// here: the connection service doesn't say which calls it makes.
var sheetValueReads = []string{
	"googlesheets GOOGLESHEETS_VALUES_GET", "googlesheets GOOGLESHEETS_BATCH_GET",
	"googlesheets GOOGLESHEETS_SPREADSHEETS_VALUES_BATCH_GET_BY_DATA_FILTER",
	"googlesuper GOOGLESUPER_VALUES_GET", "googlesuper GOOGLESUPER_BATCH_GET",
	"googlesuper GOOGLESUPER_BATCH_GET_SPREADSHEET_VALUES",
	"googlesuper GOOGLESUPER_SPREADSHEETS_VALUES_BATCH_GET_BY_DATA_FILTER",
	"googledrive GOOGLEDRIVE_BATCH_GET_SPREADSHEET_VALUES",
}

// Invariant: a tool with no verb a rule knows is a read when somebody read the vendor call it makes, on planque's grants alone; and its row names that call, so a practice run may look with it
// Category: authority
// Attack: a person's own server names its app and tool as Google's to have a call let through; the vendor marks the tool
// destructive; the relay doesn't mark it read-only; the name pins an operation that writes
// Refused: each stays closed; the same tool on one of planque's grants is a read that asks nothing
func TestASheetsCellsAreReadByTheirRow(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	grant := testPlanque + "/mcp/acct/grt_1"
	for _, e := range sheetValueReads {
		app, name, _ := strings.Cut(e, " ")
		tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Mode: ModeRelay, UpstreamURL: grant, Audience: grant,
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}
		if c, by := tool.ClassBy(); c != ClassRead || by != "" {
			t.Errorf("%s: %s by %q, want the read its row says", e, c, by)
		}
		if tool.howLookIsKnown() == "" {
			t.Errorf("%s: its row names no call, so a practice run can't look at the sheet", e)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", e, got)
		}
		for why, change := range map[string]func(*Tool){
			"on a person's own server":                func(x *Tool) { x.UpstreamURL, x.Audience = "https://mine.example/mcp", "https://mine.example/mcp" },
			"marked destructive":                      func(x *Tool) { x.DestructiveHint = true },
			"not marked read-only":                    func(x *Tool) { x.ReadOnly = false },
			"pinned to an operation that moves money": func(x *Tool) { x.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"PostRefunds"}`) },
			"pinned to an operation that writes":      func(x *Tool) { x.FixedArgs = json.RawMessage(`{"stripe_api_operation_id":"PostCustomers"}`) },
		} {
			x := tool
			change(&x)
			if c, _ := x.ClassBy(); c == ClassRead {
				t.Errorf("%s, %s: a read", e, why)
			}
		}
	}
}
