package e2e

import (
	"strings"
	"testing"
)

// Invariant: a look at somebody else's record waits for its owner until their Card opens it by what it reads, and then it runs with no question
// Category: authority
// Attack: a Card that counts reads, or that opens the tool for what can't be undone, or for one of two things in the answer, lets a taf read an employee's ids and bank
// Refused: each such call waits, on planque's grant (permit mode) and on a verified call to the relay, and reaches no tool
func TestSomebodyElsesRecordIsReadOnlyByItsOwnOpening(t *testing.T) {
	const id = `"employee_id":{"type":"string"}`
	opens := map[string]map[string]any{"whole": {"class": "irreversible"}, "half": {"class": "irreversible", "argument": "about", "value": "ids"},
		"both": {"class": "irreversible", "argument": "about", "value": "ids bank"}, "health": {"class": "irreversible", "argument": "about", "value": "health"}}
	rig := newCallRig(t, 100, func(l look, _, grant map[string]any) {
		if o := opens[l.action]; o != nil {
			grant["opens"] = []map[string]any{o}
		}
	}, look{"BEXIO_GET_EMPLOYEE", "unopened", id}, look{"BEXIO_GET_EMPLOYEE", "whole", id}, look{"BEXIO_GET_EMPLOYEE", "half", id}, look{"BEXIO_GET_EMPLOYEE", "both", id},
		look{"BEXIO_GET_EMPLOYEE_ABSENCE", "health", id})
	for _, action := range []string{"unopened", "whole", "half"} {
		for _, name := range []string{action, action + "_verify"} {
			if sent, answer := rig.call(name, map[string]any{"employee_id": "7"}); sent || strings.Contains(answer, "mandate_category_closed") {
				t.Errorf("%s should wait for its owner: %v %s", name, sent, answer)
			}
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a look that waits reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	for _, action := range []string{"both", "health"} {
		for _, name := range []string{action, action + "_verify"} {
			if sent, answer := rig.call(name, map[string]any{"employee_id": "7"}); !sent {
				t.Errorf("%s: %s", name, answer)
			}
		}
	}
	if rig.onGrant() != 2 || rig.onRelay() != 2 {
		t.Errorf("each once each way: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
}
