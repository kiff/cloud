package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// A pay handed over to buy says it's sent for payment, never done, until its purchase ends; one that ended with
// nothing bought says not bought, never "the app refused it", in every language.
// Category: money
func TestAPayHandedOverSaysSentForPaymentThenBoughtOrNot(t *testing.T) {
	row := func(o tooloutcome.Outcome) *proposals.CallRow {
		return &proposals.CallRow{Held: true, DecisionRow: proposals.DecisionRow{ToolOutcome: &o}}
	}
	en := words.Of(words.Parse("en"))
	if kind, detail := callExecuted(row(tooloutcome.Outcome{Status: tooloutcome.Sending, Code: purchase.CodePurchase}), en); kind != "sending" ||
		detail != "Approved by you, and sent for payment: waiting for the shop to confirm the order" {
		t.Fatalf("sending: %s %q", kind, detail)
	}
	// Unknown: the card may have been charged. Never "nothing is bought", never "not bought".
	kind, detail := callExecuted(row(tooloutcome.Outcome{Status: tooloutcome.Unknown, Code: purchase.CodePurchase}), en)
	if kind != "unknown" || detail != "Approved by you, and sent for payment, but its outcome isn't known: the card may have been charged, so check the shop's order and the card before paying again" {
		t.Fatalf("unknown: %s %q", kind, detail)
	}
	if kind, detail := callExecuted(row(tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: purchase.RefusedByPurchase, Code: purchase.OutcomeNotOrdered}), en); kind != "not_done" ||
		detail != "Not bought: the shop didn't confirm the order." {
		t.Fatalf("not bought: %s %q", kind, detail)
	}
	// Any other sending call keeps its line.
	if _, detail := callExecuted(row(tooloutcome.Outcome{Status: tooloutcome.Sending}), en); detail != "Approved by you, and sent: waiting for the tool's answer" {
		t.Fatalf("other sending: %q", detail)
	}
	for _, l := range []string{"de", "es", "fr", "it", "nl", "pl", "pt"} {
		w := words.Of(words.Parse(l))
		if w.NotBought == "" || w.NotBought == en.NotBought || w.PaySending("x") == en.PaySending("x") || w.PaySending("x")[:1] != "x" ||
			w.PayUnknown("x") == en.PayUnknown("x") || w.PayUnknown("x")[:1] != "x" {
			t.Errorf("%s: %q %q", l, w.NotBought, w.PaySending("x"))
		}
	}
}
