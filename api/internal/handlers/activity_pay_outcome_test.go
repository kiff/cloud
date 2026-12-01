package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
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

// The reader the API is wired with keeps every read the handlers find by asserting it on their outcomes reader: a
// held call's arguments, its evidence, what the gateway verified and "Did this happen?". Wrapping it hid them, and
// every hold read as arguments unavailable.
var (
	_ tooloutcome.Reader          = purchase.PostgresPayOutcomes{}
	_ tooloutcome.ArgumentsReader = purchase.PostgresPayOutcomes{}
	_ tooloutcome.EvidenceReader  = purchase.PostgresPayOutcomes{}
	_ tooloutcome.VerifiedReader  = purchase.PostgresPayOutcomes{}
	_ happenedStore               = purchase.PostgresPayOutcomes{}
)

type outcomesOnly struct{}

func (outcomesOnly) Outcomes(context.Context, string, []string) (map[string]tooloutcome.Outcome, error) {
	return map[string]tooloutcome.Outcome{}, nil
}

// Invariant: a gateway hold is never taken as no sealed fill because its arguments can't be read
// Category: security
// Attack: an outcomes reader without Arguments (a wrapper that hid it) made every gateway hold "not sealed", so a
// sealed fill escaped the approve-once-with-the-phone's-release rule
// Refused: sealedFillHold answers an error for a gateway hold it can't read, and nothing where there's no reader at all
func TestASealedFillCheckFailsClosedWithoutTheArguments(t *testing.T) {
	e := mandate.Exception{ProposalID: "tc-1", Request: mandate.Request{Domain: gatewayDomain}}
	if _, err := (&MandatesHandler{outcomes: outcomesOnly{}}).sealedFillHold(context.Background(), "t_acme", e); err == nil {
		t.Fatal("a gateway hold whose arguments can't be read was taken as no sealed fill")
	}
	if sealed, err := (&MandatesHandler{}).sealedFillHold(context.Background(), "t_acme", e); err != nil || sealed {
		t.Fatalf("no reader at all: %v %v", sealed, err)
	}
}
