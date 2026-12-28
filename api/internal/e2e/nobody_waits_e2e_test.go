package e2e

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a schedule's check of a look is made where its Card asks nobody and counts nothing for its owner; else it reaches no tool, uses none of the count and is told a code
// Category: authority
// Attack: a check goes before the one look a day that a person allowed, or before a look that asks each time, on planque's grant (permit mode) and on a verified call
// Refused: each with asks_first, before the tool; the run's own look goes after it, and the next one waits for its owner
func TestAScheduledCheckLeavesItsRunTheCount(t *testing.T) {
	const id = `"employee_id":{"type":"string"}`
	looks := []look{{"GMAIL_FETCH_EMAILS", "mails", ""}, {"BEXIO_GET_EMPLOYEE", "employee", id}}
	counted := newLookRig(t, 2, looks...)
	notMade := func(rig lookRig, action string, args map[string]any) {
		t.Helper()
		if sent, answer := rig.check(action, args); sent || !strings.Contains(answer, "asks_first") || strings.Contains(answer, "exception") || strings.Contains(answer, "calls a day") {
			t.Errorf("%s: %v %s", action, sent, answer)
		}
	}
	for _, action := range []string{"mails", "mails_verify"} {
		notMade(counted, action, map[string]any{})
	}
	if counted.onGrant() != 0 || counted.onRelay() != 0 {
		t.Fatal("a check of a counted look reached its tool")
	}
	for _, action := range []string{"mails", "mails_verify"} { // the whole count is there for the run
		if sent, answer := counted.call(action, map[string]any{}); !sent {
			t.Errorf("the run's own %s: %s", action, answer)
		}
	}
	if sent, answer := counted.call("mails", map[string]any{}); sent {
		t.Errorf("a third in the day: %s", answer)
	}

	kiffsOwn := []map[string]any{{"quantity": "count", "limit": mandate.GuardLimit, "window": "calendar_day", "origin": string(mandate.OriginGuard)}}
	free := newLimitRig(t, kiffsOwn, func(l look, _, grant map[string]any) {
		if l.action == "employee" { // opened, and not by what it reads, so each look asks
			grant["opens"] = []map[string]any{{"class": "irreversible"}}
		}
	}, looks...)
	for _, action := range []string{"mails", "mails_verify"} {
		if sent, answer := free.check(action, map[string]any{}); !sent {
			t.Errorf("a check nobody counts: %s %s", action, answer)
		}
	}
	for _, action := range []string{"employee", "employee_verify"} {
		notMade(free, action, map[string]any{"employee_id": "7"})
	}
	if free.onGrant() != 1 || free.onRelay() != 1 {
		t.Errorf("each look once each way: grant %d, relay %d", free.onGrant(), free.onRelay())
	}
}
