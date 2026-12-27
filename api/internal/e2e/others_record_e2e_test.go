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

// Invariant: Stripe's look at one payment tells who paid, so it waits until its Card opens it by that, on a sign-in at Stripe, and the
// list and the search of payments go as they did
// Category: authority
// Attack: a Card signed before, that lets the look run or opens the tool for money, has the payer's name and mail read with nobody asked
// Refused: each such call waits; opened, it reaches its tool on planque's grant, and off it, where its receipt's link comes too, it still waits
func TestWhoPaidIsReadOnlyByItsOwnOpening(t *testing.T) {
	const id = `"id":{"type":"string"}`
	opens := map[string]map[string]any{"before_for_money": {"class": "money"}, "half": {"class": "irreversible", "argument": "about", "value": "pay"},
		"opened": {"class": "irreversible", "argument": "about", "value": "payer"}}
	rig := newCallRig(t, 100, func(l look, _, grant map[string]any) {
		if o := opens[l.action]; o != nil {
			grant["opens"] = []map[string]any{o}
		}
	}, look{"STRIPE_RETRIEVE_CHARGE", "before", id}, look{"STRIPE_RETRIEVE_CHARGE", "before_for_money", id}, look{"STRIPE_RETRIEVE_CHARGE", "half", id},
		look{"STRIPE_RETRIEVE_CHARGE", "opened", id}, look{"STRIPE_LIST_CHARGES", "list", id}, look{"STRIPE_SEARCH_CHARGES", "search", id})
	for _, name := range []string{"before", "before_for_money", "half", "before_for_money_verify", "opened_verify"} {
		if sent, answer := rig.call(name, map[string]any{"id": "ch_1"}); sent {
			t.Errorf("%s should wait for its owner: %s", name, answer)
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a look that waits reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	for _, name := range []string{"opened", "list", "search"} {
		if sent, answer := rig.call(name, map[string]any{"id": "ch_1"}); !sent {
			t.Errorf("%s: %s", name, answer)
		}
	}
	if rig.onGrant() != 3 || rig.onRelay() != 0 {
		t.Errorf("each once on planque's grant: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
}
