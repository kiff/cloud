package gateway

import "testing"

// Cal.com's private links are booking URLs for an event type that isn't
// listed: each answer's bookingUrl lets whoever holds it book, until it
// expires or is used up. A list of them is a way in, not a read, even with
// the vendor's read-only mark.
func TestCalPrivateLinksAreNotPlainReads(t *testing.T) {
	for _, rt := range []realTool{
		{"cal", "CAL_GET_EVENT_TYPE_PRIVATE_LINKS", "answers each private link's bookingUrl"},
		{"cal", "CAL_GET_PRIVATE_LINKS", "answers a team event type's private booking URLs"},
	} {
		tl := rt.managed()
		tl.ReadOnly = true
		if c, why := tl.ClassBy(); !c.Gated() {
			t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
		}
	}
}
