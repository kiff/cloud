package gateway

import "testing"

// Calendly's scheduling link create answers booking_url, the link that books
// the owner's event type: an invitee opens it with no sign-in, and it books
// up to max_event_count times (Calendly's API reference, "Create Single-Use
// Scheduling Link"). A Card's count opening it once hands out a booking
// link on each later call, as Cal.com's private link update did, so it asks
// on every call.
func TestACalendlySchedulingLinkCreateAsksEveryCall(t *testing.T) {
	for _, name := range []string{"CALENDLY_CREATE_SINGLE_USE_SCHEDULING_LINK", "CALENDLY_CREATE_SCHEDULING_LINK"} {
		tool := realTool{"calendly", name, "answers a booking link"}.managed()
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}
