package gateway

import "testing"

// Invariant: a change of an event that's there is one that can reach its guests
// Category: truth of what's said
// Attack: a call names an event and a new time, and nothing says that it has guests, whom the calendar's own server then tells
// Refused: each such tool is one somebody read, and what it does can't be undone, whatever fields the call sends
func TestAChangeOfAnEventCanReachItsGuests(t *testing.T) {
	for _, name := range []string{"GOOGLECALENDAR_PATCH_EVENT", "GOOGLECALENDAR_UPDATE_EVENT", "GOOGLECALENDAR_EVENTS_MOVE"} {
		tool := ClassifyTool{VendorTool: name, App: "googlecalendar", InputSchema: []byte(`{"type":"object","properties":{"event_id":{"type":"string"},"start_datetime":{"type":"string"}}}`)}.tool()
		if r := tool.ClassRecord(); !r.Known || r.Unproved || r.Class != string(ClassIrreversible) || r.Conditioned || r.Sheds {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
