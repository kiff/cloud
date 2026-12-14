package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// gateCall is a K4 call shaped as KIFF's classInto sends it: money always
// asks each call; an irreversible call asks unless the Cards answer it, and
// they may only when a review (or a signed kind) proved its class; a delete
// asks nothing of its own.
func gateCall(action, class string, reviewed bool, args map[string]string) mandate.Request {
	r := req("agent://refund-agent", action, "", map[string]int64{"amount_cents": 100})
	r.K4, r.Class, r.ClassArgs = true, class, args
	if class == mandate.ClassMoney || class == mandate.ClassIrreversible {
		r.OwnerAsk, r.OwnerAskWhy = "each_call", ownerAskWhy
		r.OwnerAskUnlessCounted = class == mandate.ClassIrreversible && reviewed
	}
	return r
}

func gateCard(id string, grants []mandate.Grant, aggs ...mandate.Aggregate) mandate.Mandate {
	return mandate.Mandate{
		ID: id, TenantID: "t1", Subject: "agent://refund-agent", Domain: "billing", Environment: "prod",
		Grants: grants, Aggregates: aggs, OnExceed: mandate.OnExceedOwner,
		ValidFrom: base.Add(-24 * time.Hour), ValidUntil: base.Add(24 * time.Hour),
	}
}

// Invariant: what a Card's "may do" line says for a gated kind is what KIFF decides for that call: money asks each call where it's opened and is closed where it isn't, whatever the lookups were drafted as; an irreversible call runs within the Card's count only when a review proved its class; a delete the Card opens runs, and one it doesn't is closed.
// Category: authority
// Attack: an app draws "asks you every time" for a money lookup KIFF refuses, "closed" for a delete KIFF runs, or "within limits" for an irreversible call no review proved, so the person signs a Card that does other than it says
// Refused: unopened gated classes are category_closed; money is held for the owner each call; an unreviewed irreversible call is held each call whatever the count; a reviewed one past the count is held
func TestTheGatedKindsDecideAsTheCardLineMustSay(t *testing.T) {
	dayCount := func(n int64) mandate.Aggregate {
		return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: n, Window: mandate.WindowCalendarDay}
	}
	daySum := mandate.Aggregate{Quantity: amountQ, Limit: 40800, Window: mandate.WindowCalendarDay}
	money := []mandate.Opening{{Class: mandate.ClassMoney}}

	// Case A, the Refunds desk Card: the refund opens money, three lookups
	// open nothing, list_refunds opens money only in test mode.
	desk := gateCard("card-desk", []mandate.Grant{
		{Action: "refund", Opens: money},
		{Action: "search_charges"}, {Action: "list_payment_intents"}, {Action: "retrieve_refund"},
		{Action: "list_refunds", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Argument: "livemode", Value: "false"}}},
	}, daySum)

	// Case B, an invoice Card that runs 20 calls a day on its own.
	invoices := gateCard("card-inv", []mandate.Grant{
		{Action: "send_invoice", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}},
		{Action: "void_invoice", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}},
		{Action: "delete_draft", Opens: []mandate.Opening{{Class: mandate.ClassDelete}}},
		{Action: "archive_customer"},
	}, dayCount(20))

	// The refund on a Card that also runs 20 calls a day on its own: money
	// still asks each call.
	countedDesk := gateCard("card-desk-n", []mandate.Grant{{Action: "refund", Opens: money}}, daySum, dayCount(20))

	cases := []struct {
		name string
		card mandate.Mandate
		call mandate.Request
		used int64
		want mandate.Outcome
	}{
		{"A refund, money opened", desk, gateCall("refund", mandate.ClassMoney, true, nil), 0, mandate.OutcomeOwnerRequired},
		{"A refund, money opened, on a counted Card", countedDesk, gateCall("refund", mandate.ClassMoney, true, nil), 0, mandate.OutcomeOwnerRequired},
		{"A search_charges, money not opened", desk, gateCall("search_charges", mandate.ClassMoney, true, nil), 0, mandate.OutcomeCategoryClosed},
		{"A list_payment_intents, money not opened", desk, gateCall("list_payment_intents", mandate.ClassMoney, true, nil), 0, mandate.OutcomeCategoryClosed},
		{"A retrieve_refund, money not opened", desk, gateCall("retrieve_refund", mandate.ClassMoney, true, nil), 0, mandate.OutcomeCategoryClosed},
		{"A list_refunds in test mode", desk, gateCall("list_refunds", mandate.ClassMoney, true, map[string]string{"livemode": "false"}), 0, mandate.OutcomeOwnerRequired},
		{"A list_refunds live", desk, gateCall("list_refunds", mandate.ClassMoney, true, map[string]string{"livemode": "true"}), 0, mandate.OutcomeCategoryClosed},
		{"A list_refunds, no mode said", desk, gateCall("list_refunds", mandate.ClassMoney, true, nil), 0, mandate.OutcomeCategoryClosed},
		{"B send_invoice reviewed, inside the count", invoices, gateCall("send_invoice", mandate.ClassIrreversible, true, nil), 0, mandate.OutcomeWithinLimit},
		{"B send_invoice reviewed, at the count", invoices, gateCall("send_invoice", mandate.ClassIrreversible, true, nil), 20, mandate.OutcomeOwnerRequired},
		{"B void_invoice not reviewed", invoices, gateCall("void_invoice", mandate.ClassIrreversible, false, nil), 0, mandate.OutcomeOwnerRequired},
		{"B delete_draft, delete opened", invoices, gateCall("delete_draft", mandate.ClassDelete, false, nil), 0, mandate.OutcomeWithinLimit},
		{"B archive_customer, delete not opened", invoices, gateCall("archive_customer", mandate.ClassDelete, false, nil), 0, mandate.OutcomeCategoryClosed},
		{"B send_invoice as money (a reviewed row says so)", invoices, gateCall("send_invoice", mandate.ClassMoney, true, nil), 0, mandate.OutcomeCategoryClosed},
	}
	for _, c := range cases {
		d, err := mandate.Trial([]mandate.Mandate{c.card}, c.call, used(c.used), base)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d.Outcome != c.want {
			t.Errorf("%s: got %s, want %s (%s)", c.name, d.Outcome, c.want, d.Reason)
		}
	}

	// The irreversible case beside them: the same reviewed call on a Card with
	// no count asks too, and one of two covering Cards counting isn't enough.
	noCount := gateCard("card-nc", []mandate.Grant{{Action: "send_invoice", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}})
	for _, ms := range [][]mandate.Mandate{{noCount}, {invoices, noCount}} {
		d, err := mandate.Trial(ms, gateCall("send_invoice", mandate.ClassIrreversible, true, nil), used(0), base)
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Errorf("reviewed, not every Card counts (%d Cards): %+v %v", len(ms), d, err)
		}
	}
}
