package e2e

import (
	"strings"
	"testing"
)

// Invariant: a call that its connection refused before sending anything isn't one of the "two a day" a person allowed
// Category: authority
// Attack: a server that isn't their connection's says the same words, so that its calls are never counted
// Refused: only the connection's own word gives the room back, on a relay's call (permit mode); a verified call that is
// answered with the same words counts, the one past two waits for the person, and so does the relay's next
func TestARefusalBeforeSendingLeavesThePersonsCount(t *testing.T) {
	rig := newLimitRig(t, []map[string]any{
		{"quantity": "count", "limit": 2, "window": "calendar_day", "measure": "effects"},
		{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"},
	}, func(look, map[string]any, map[string]any) {}, look{"ZENDESK_GET_TICKET_FOLLOWERS", "followers", `"ticket_id":{"type":"integer"},"id":{"type":"string"}`})
	const settled = `"connection_refusal":"not_as_approved"`
	refused := func(name string) (bool, string) {
		return rig.call(name, map[string]any{"ticket_id": 42, "id": "refused-before-sending"})
	}
	for i := range 4 {
		if went, answer := refused("followers"); !went || !strings.Contains(answer, settled) {
			t.Fatalf("refusal %d by the connection: %v %s", i+1, went, answer)
		}
	}
	for i := range 2 {
		if went, answer := refused("followers_verify"); !went || strings.Contains(answer, settled) {
			t.Fatalf("call %d of 2 to a server that isn't the connection's: %v %s", i+1, went, answer)
		}
	}
	for _, name := range []string{"followers_verify", "followers"} {
		if went, answer := refused(name); went || !strings.Contains(answer, `"state":"held"`) {
			t.Errorf("%s past two should wait: %v %s", name, went, answer)
		}
	}
	if rig.onGrant() != 4 || rig.onRelay() != 2 {
		t.Errorf("what reached a tool: %d on the grant, %d on the relay", rig.onGrant(), rig.onRelay())
	}
}
