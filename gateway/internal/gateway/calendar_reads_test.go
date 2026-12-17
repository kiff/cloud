package gateway

import (
	"strings"
	"testing"
)

// calendarEventReads answer events as Google's Calendar API returns them:
// each event's Meet link (hangoutLink), its conference entry points (a uri to
// join, with a pin or passcode where the call has one) and its attachments'
// links. A Meet link lets anyone with it ask to join, so each read hands out
// a way into the call and asks on every call.
var calendarEventReads = []string{
	"EVENTS_LIST", "EVENTS_GET", "EVENTS_INSTANCES", "EVENTS_LIST_ALL_CALENDARS",
}

// calendarHeldReads answer no link and no token: one calendar-list entry,
// free and busy times, the colour palette and the user's settings. Their
// names have no verb a rule knows, so without a row each is held as unknown
// and asked on every call; held by review, a Card's count answers it.
var calendarHeldReads = []string{
	"CALENDAR_LIST_GET", "FREE_BUSY_QUERY", "COLORS_GET", "SETTINGS_GET", "SETTINGS_LIST",
}

var calendarApps = map[string]string{"googlecalendar": "GOOGLECALENDAR_", "googlesuper": "GOOGLESUPER_"}

func TestEachCalendarEventReadHandsOutAndAsksEveryCall(t *testing.T) {
	for app, prefix := range calendarApps {
		for _, n := range calendarEventReads {
			name := prefix + n
			tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Universal: true}
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s %s: %s, want irreversible", app, name, c)
			}
			if got := tool.HandsOutCalls(); got != HandsOutEvery {
				t.Errorf("%s %s: hands out on %q calls, want %q", app, name, got, HandsOutEvery)
			}
		}
	}
}

func TestEachHeldCalendarReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	for app, prefix := range calendarApps {
		for _, n := range calendarHeldReads {
			name := prefix + n
			tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Universal: true}
			if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
				t.Errorf("%s %s: %s by %q, want irreversible from a reviewed row", app, name, c, by)
			}
			if got := tool.HandsOutCalls(); got != HandsOutNone {
				t.Errorf("%s %s: hands out on %q calls, want none", app, name, got)
			}
		}
	}
}

// The rows never lower: on a tool the connection service doesn't mark
// read-only, each is still irreversible.
func TestACalendarRowNeverLowersAnUnmarkedTool(t *testing.T) {
	for app, prefix := range calendarApps {
		for _, n := range append(append([]string{}, calendarEventReads...), calendarHeldReads...) {
			name := prefix + n
			tool := Tool{Name: name, VendorTool: name, App: app, Universal: true}
			if c, _ := tool.ClassBy(); c != ClassIrreversible {
				t.Errorf("%s %s unmarked: %s, want irreversible", app, name, c)
			}
		}
	}
}

// Each identity read's why names the URL fields its answer carries, for the
// field-by-field review.
func TestEachWhoAmIWhyNamesItsURLFields(t *testing.T) {
	whys := map[string]string{}
	for _, r := range handOutRows(t) {
		whys[r.app+" "+r.name] = r.why
	}
	for _, e := range whoAmIReads {
		why, ok := whys[e]
		if !ok {
			t.Errorf("%s: no row", e)
			continue
		}
		if !strings.Contains(why, "URL fields, for review:") {
			t.Errorf("%s: its why names no URL fields", e)
		}
	}
}
