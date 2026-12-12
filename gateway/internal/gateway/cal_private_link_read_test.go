package gateway

import "testing"

// A Cal.com private link is a booking URL for an event type, hash-based and
// unguessable, that the owner limits by uses or by date: "Anyone with a
// private URL can use it while it is valid" (Cal.com's help on private links).
// Reading the links answers each bookingUrl, which lets whoever holds it book,
// so the reads ask on every call, as Calendly's invitee links do.
func TestACalPrivateLinkReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"CAL_GET_PRIVATE_LINKS", "CAL_GET_EVENT_TYPE_PRIVATE_LINKS"} {
		tool := realTool{"cal", name, "answers private booking links"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}
