package gateway

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// A money lookup (a tool that only reads, which KIFF classes money: Stripe's
// payment list) on a Card set to refuse says so on kiff_card's line, with how
// its owner's Card is drafted again: the Refunds desk's lookups sat on the
// refund's refused Card, KIFF refused each with mandate_limit_reached, and
// Coach, reading the Card, answered "no change". KIFF asks the owner for
// every money call, lookups included, so on a Card that comes home a lookup
// asks, whatever its totals or the tools it shares: those lines say nothing
// of a redraft. The shapes are the decision test's in apps/api
// (TestAMoneyLookupAsksOnACardThatComesHomeAndIsRefusedOnlyByOneSetToRefuse).
// Refused: a redraft line where KIFF would ask, or none where it refuses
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
	twenty := kiffapi.CardLimit{Quantity: "count", Limit: 20, Window: "calendar_day", Remaining: 20, Status: "ok"}
	sum := kiffapi.CardLimit{Quantity: "sum(amount_cents)", Limit: 40800, Window: "calendar_day", Remaining: 40800, Status: "ok"}
	card := func(c kiffapi.Card) kiffapi.AgentCard {
		c.ID = "mdt-x"
		return kiffapi.AgentCard{AgentID: "refunds", Cards: []kiffapi.Card{c}}
	}
	alone := []kiffapi.CardGrant{{Action: "list_payments"}}
	shared := []kiffapi.CardGrant{{Action: "list_payments"}, {Action: "refund", PerActionMax: []kiffapi.PerActionMax{{Quantity: "sum(amount_cents)", Max: 20400}}}}
	for _, c := range []struct {
		name    string
		card    kiffapi.Card
		redraft bool
	}{
		{"its own Card, a count of 0", kiffapi.Card{Grants: alone, Limits: []kiffapi.CardLimit{held, guard}, OnExceed: "owner"}, false},
		{"a count of 20", kiffapi.Card{Grants: alone, Limits: []kiffapi.CardLimit{twenty}, OnExceed: "owner"}, false},
		{"KIFF's ceiling alone", kiffapi.Card{Grants: alone, Limits: []kiffapi.CardLimit{guard}, OnExceed: "owner"}, false},
		{"the refund's Card that comes home", kiffapi.Card{Grants: shared, Limits: []kiffapi.CardLimit{sum, guard}, OnExceed: "owner"}, false},
		{"the refund's Card set to refuse", kiffapi.Card{Grants: shared, Limits: []kiffapi.CardLimit{sum, guard}, OnExceed: "refuse"}, true},
		{"its own Card set to refuse", kiffapi.Card{Grants: alone, Limits: []kiffapi.CardLimit{twenty}, OnExceed: "refuse"}, true},
		{"money closed (its closed words instead)", kiffapi.Card{Grants: []kiffapi.CardGrant{{Action: "list_payments", Closed: []string{"money"}}}, Limits: []kiffapi.CardLimit{sum}, OnExceed: "refuse"}, false},
	} {
		line := cardLineWith(card(c.card), lookup, true, lookups)
		said := strings.Contains(line, "Draft the money lookups onto a Card of their own")
		if said != c.redraft {
			t.Errorf("%s: redraft %v, want %v: %s", c.name, said, c.redraft, line)
		}
		if c.redraft && (!strings.Contains(line, "this Card refuses a call it would ask about") || !strings.Contains(line, "Never a new connection")) {
			t.Errorf("%s: %s", c.name, line)
		}
		if strings.Contains(line, "10000") {
			t.Errorf("%s: KIFF's ceiling said: %s", c.name, line)
		}
	}
	refusing := kiffapi.Card{Grants: shared, Limits: []kiffapi.CardLimit{sum}, OnExceed: "refuse"}
	for name, line := range map[string]string{
		"the refund on its Card":   cardLineWith(card(refusing), refund, true, lookups),
		"no tools (a description)": cardLine(card(refusing), lookup, false),
	} {
		if strings.Contains(line, "Draft the money lookups") {
			t.Errorf("%s: %s", name, line)
		}
	}
}

// A money lookup on the refund's Card set to refuse, beside a Card for it
// that comes home (the desk's two Cards, held and refused), is held by the
// Card that comes home: KIFF puts the owner's ask there alone. Its line says
// nothing of a redraft. With no Card for it that comes home, or one whose
// money is closed, the refuse Card's line still says it refuses.
func TestALookupBesideACardThatComesHomeIsHeldThereNotRedrafted(t *testing.T) {
	lookup := realTool{"stripe", "STRIPE_LIST_PAYMENT_INTENTS", "x"}.managed()
	lookup.Name, lookup.ReadOnly = "list_payments", true
	refund := realTool{"stripe", "STRIPE_CREATE_REFUND", "x"}.managed()
	refund.Name = "refund"
	lookups := moneyLookups([]Tool{lookup, refund})
	held := kiffapi.CardLimit{Quantity: "count", Limit: 0, Window: "calendar_day", Status: "ok"}
	sum := kiffapi.CardLimit{Quantity: "sum(amount_cents)", Limit: 40800, Window: "calendar_day", Remaining: 40800, Status: "ok"}
	shared := []kiffapi.CardGrant{{Action: "list_payments"}, {Action: "refund", PerActionMax: []kiffapi.PerActionMax{{Quantity: "sum(amount_cents)", Max: 20400}}}}
	refusing := kiffapi.Card{ID: "mdt-refused", Grants: shared, Limits: []kiffapi.CardLimit{sum}, OnExceed: "refuse"}
	for _, c := range []struct {
		name    string
		home    *kiffapi.Card
		redraft bool
	}{
		{"beside the held Card", &kiffapi.Card{ID: "mdt-held", Grants: shared, Limits: []kiffapi.CardLimit{held}, OnExceed: "owner"}, false},
		{"beside a held Card for the refund only", &kiffapi.Card{ID: "mdt-held", Grants: []kiffapi.CardGrant{{Action: "refund"}}, Limits: []kiffapi.CardLimit{held}, OnExceed: "owner"}, true},
		{"beside a held Card with money closed", &kiffapi.Card{ID: "mdt-held", Grants: []kiffapi.CardGrant{{Action: "list_payments", Closed: []string{"money"}}}, Limits: []kiffapi.CardLimit{held}, OnExceed: "owner"}, true},
		{"beside a second Card set to refuse, with money open", &kiffapi.Card{ID: "mdt-ceilings-2", Grants: shared, Limits: []kiffapi.CardLimit{sum}, OnExceed: "refuse"}, true},
		{"alone", nil, true},
	} {
		cards := []kiffapi.Card{refusing}
		if c.home != nil {
			cards = append(cards, *c.home)
		}
		line := cardLineWith(kiffapi.AgentCard{AgentID: "refunds", Cards: cards}, lookup, true, lookups)
		if said := strings.Contains(line, "Draft the money lookups onto a Card of their own"); said != c.redraft {
			t.Errorf("%s: redraft %v, want %v: %s", c.name, said, c.redraft, line)
		}
	}
}
