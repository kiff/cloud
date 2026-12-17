package gateway

import (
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
		tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Universal: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", e, c, by)
		}
		if got := tool.HandsOutCalls(); got != HandsOutNone {
			t.Errorf("%s: hands out on %q calls, want none", e, got)
		}
		unmarked := Tool{Name: name, VendorTool: name, App: app, Universal: true}
		if c, _ := unmarked.ClassBy(); c != ClassIrreversible {
			t.Errorf("%s unmarked: %s, want irreversible", e, c)
		}
	}
}
