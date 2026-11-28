package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// The gateway's invoice values and refusal are facts about the call: taken
// out before it's compared, recorded or decided; read only from the
// gateway's domain; and kept only as strings under the ask's own keys.
func TestTheInvoiceAskValuesAndRefusalAreTakenOutAndReadOnlyFromTheGateway(t *testing.T) {
	gw, other := domain.Spec{Domain: gatewayDomain}, domain.Spec{Domain: "runtime"}
	prop := kiffproposal.ActionProposal{Parameters: map[string]any{"id": "inv-1",
		GatewayOwnerAskParam:       words.OwnerAskInvoiceSend,
		GatewayOwnerAskValuesParam: map[string]any{"client": "Acme", "amount": "1.00", "extra": "x", "number": 7},
		GatewayInvoiceRefusedParam: "invoice_recipient_not_on_file"}}

	v, rest := takeOwnerAskValues(gw, prop)
	if len(v) != 2 || v["client"] != "Acme" || v["amount"] != "1.00" {
		t.Fatalf("values: %v", v)
	}
	if _, in := rest.Parameters[GatewayOwnerAskValuesParam]; in {
		t.Fatal("the values stayed in")
	}
	if _, in := prop.Parameters[GatewayOwnerAskValuesParam]; !in {
		t.Fatal("the caller's map changed")
	}
	if v, _ := takeOwnerAskValues(other, prop); v != nil {
		t.Fatalf("another domain's values were read: %v", v)
	}
	if r, _ := takeInvoiceRefused(gw, prop); r != "invoice_recipient_not_on_file" {
		t.Fatalf("refused: %q", r)
	}
	if r, _ := takeInvoiceRefused(other, prop); r != "" {
		t.Fatalf("another domain's refusal was read: %q", r)
	}
	unknown := kiffproposal.ActionProposal{Parameters: map[string]any{GatewayInvoiceRefusedParam: "made_up"}}
	if r, _ := takeInvoiceRefused(gw, unknown); r != reasonInvoiceUnread {
		t.Fatalf("an unknown refusal still refuses, as unread: %q", r)
	}
	// takeOwnerAsk takes all three: compared and recorded without them.
	code, rest := takeOwnerAsk(gw, prop)
	if code != words.OwnerAskInvoiceSend || len(rest.Parameters) != 1 || rest.Parameters["id"] != "inv-1" {
		t.Fatalf("takeOwnerAsk: %q %v", code, rest.Parameters)
	}
}

func TestInvoiceValuesWordTheAskOnlyBesideAnInvoiceCode(t *testing.T) {
	v := map[string]string{"client": "Acme", "amount": "1.00"}
	ctx := withOwnerAskValues(context.Background(), words.OwnerAskSealedMoney, v)
	if ownerAskValuesFrom(ctx) != nil {
		t.Fatal("values kept beside another code")
	}
	ctx = withOwnerAsk(withOwnerAskValues(context.Background(), words.OwnerAskInvoiceFinalise, v), words.OwnerAskInvoiceFinalise)
	if got := ownerAskWhyFrom(ctx); got != "Finalise the invoice to Acme? 1.00. After this, it can't be changed or deleted." {
		t.Fatalf("the English line: %q", got)
	}
}

// An opening in a reviewed category reads as the category's line, in the
// reader's language and once per Card, never as the tool's raw name; an
// opening in no category keeps its own words.
func TestAnOpeningInACategoryReadsAsTheCategorysLine(t *testing.T) {
	h := &MandatesHandler{titles: classedTools{
		"fin":    {Class: "irreversible", Opens: []tooloutcome.ToolOpening{{Argument: "operation", Value: "finalize", Category: "send_invoices"}}},
		"send":   {Class: "irreversible", Opens: []tooloutcome.ToolOpening{{Argument: "channel", Value: "email", Category: "send_invoices"}}},
		"refund": {Class: "money"},
	}}
	opening := func(card, action, arg, value string) cardWidening {
		o := mandate.Opening{Class: "irreversible", Argument: arg, Value: value}
		return cardWidening{Card: card, Widening: mandate.Widening{Kind: "opens", Words: "Lets " + action + " do what can't be undone", Action: action, Opening: &o}}
	}
	money := mandate.Opening{Class: "money"}
	ws := []cardWidening{opening("c1", "fin", "operation", "finalize"), opening("c1", "send", "channel", "email"),
		{Card: "c1", Widening: mandate.Widening{Kind: "opens", Words: "Lets refund move money", Action: "refund", Opening: &money}},
		opening("c2", "send", "channel", "email"),
		// Another value than the category's: its own words.
		opening("c3", "send", "channel", "by_einvoice")}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept-Language", "fr")
	got := h.categoryWords(r, "t1", ws)
	fr := words.Of(words.FR).Categories["send_invoices"]
	want := []string{fr, "Lets refund move money", fr, "Lets send do what can't be undone"}
	if len(got) != len(want) {
		t.Fatalf("lines: %+v", got)
	}
	for i, w := range want {
		if got[i].Words != w || w == "" {
			t.Errorf("line %d: %q, want %q", i, got[i].Words, w)
		}
	}
}
