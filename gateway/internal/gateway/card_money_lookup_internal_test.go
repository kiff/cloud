package gateway

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A money lookup (a tool that only reads, which KIFF classes money: Stripe's
// payment list) on a Card that refuses it with no ask says so on kiff_card's
// line, with how its owner's Card is drafted again: the Refunds desk's
// lookups sat on the refund's Card, KIFF refused each with
// mandate_limit_reached, and Coach, reading the Card, answered "no change".
// A lookup on a Card of its own (money opened, a count of 0, on_exceed owner,
// KIFF's ceiling beside it) says nothing more, nor does a tool that isn't a
// lookup, nor a line read with no tools (a tool's description).
// Refused: a refused money lookup's line with no redraft words
func TestCardLineSaysAMoneyLookupNeedsACardOfItsOwn(t *testing.T) {
	lookup := realTool{"stripe", "STRIPE_LIST_PAYMENT_INTENTS", "x"}.managed()
	lookup.Name, lookup.ReadOnly = "list_payments", true
	refund := realTool{"stripe", "STRIPE_CREATE_REFUND", "x"}.managed()
	refund.Name = "refund"
	if lookup.Class() != ClassMoney || refund.Class() != ClassMoney {
		t.Fatalf("classes: lookup %v, refund %v", lookup.Class(), refund.Class())
	}
	lookups := moneyLookups([]Tool{lookup, refund})
	if !lookups["list_payments"] || lookups["refund"] {
		t.Fatalf("money lookups: %v", lookups)
	}
	guard := kiffapi.CardLimit{Origin: "guard", Quantity: "count", Limit: 10000, Window: "calendar_day", Remaining: 10000, Status: "ok"}
	held := kiffapi.CardLimit{Quantity: "count", Limit: 0, Window: "calendar_day", Status: "ok"}
	sum := kiffapi.CardLimit{Quantity: "sum(amount_cents)", Limit: 40800, Window: "calendar_day", Remaining: 40800, Status: "ok"}
	card := func(c kiffapi.Card) kiffapi.AgentCard {
		c.ID = "mdt-x"
		return kiffapi.AgentCard{AgentID: "refunds", Cards: []kiffapi.Card{c}}
	}
	own := kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{held, guard}, OnExceed: "owner"}
	for _, c := range []struct {
		name string
		card kiffapi.Card
		why  string
	}{
		{"on the refund's Card", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}, {Action: "refund"}}, Limits: []kiffapi.CardLimit{sum, guard}, OnExceed: "owner"}, "also covers refund"},
		{"money closed", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments", Closed: []string{"money"}}}, Limits: []kiffapi.CardLimit{held}, OnExceed: "owner"}, "doesn't open money on its own"},
		{"a count above 0", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{{Quantity: "count", Limit: 20, Window: "calendar_day", Status: "ok"}}, OnExceed: "owner"}, "aren't a single count of 0"},
		{"only KIFF's ceiling", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{guard}, OnExceed: "owner"}, "has no count of 0"},
		{"refused past its totals", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}}, Limits: []kiffapi.CardLimit{held}, OnExceed: "refuse"}, "refuses a call past its totals"},
	} {
		line := cardLineWith(card(c.card), lookup, true, lookups)
		if !strings.Contains(line, c.why) || !strings.Contains(line, "Draft the money lookups onto a Card of their own") || !strings.Contains(line, "Never a new connection") {
			t.Errorf("%s: %s", c.name, line)
		}
		if strings.Contains(line, "10000") {
			t.Errorf("%s: KIFF's ceiling said: %s", c.name, line)
		}
	}
	for name, line := range map[string]string{
		"a Card of its own":        cardLineWith(card(own), lookup, true, lookups),
		"the refund on its Card":   cardLineWith(card(kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}, {Action: "refund"}}, Limits: []kiffapi.CardLimit{sum}, OnExceed: "owner"}), refund, true, lookups),
		"no tools (a description)": cardLine(card(kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments"}, {Action: "refund"}}, Limits: []kiffapi.CardLimit{sum}, OnExceed: "owner"}), lookup, false),
	} {
		if strings.Contains(line, "Draft the money lookups") {
			t.Errorf("%s: %s", name, line)
		}
	}
}
