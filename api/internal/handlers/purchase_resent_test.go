package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A pay whose case has ended is refused when it's sent again, before the Card
// is consulted: it's never decided on its old draw, so a draw the sweep gave
// back can't buy. A new checkout is a new pay, which draws anew.
// Category: authority
// Attack: the same pay re-sent after its case ended and its draw was released, to buy without using the Card's room
func TestAPaySentAgainAfterItsCaseEndedIsRefused(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	rule := &mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}}}
	f := &fakeOpener{rows: map[string]purchase.Row{}}
	h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
		purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	block := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil))
	o, _, stop := h.openPurchase(context.Background(), id, prop, pay, block)
	if stop || o == nil {
		t.Fatal("the first pay didn't open its case")
	}
	caseID := o.row.Case.CaseID
	for _, ended := range []string{purchase.StateRefused, purchase.StateExpired, purchase.StateNotBought, purchase.StateSuperseded, purchase.StateDone} {
		r := f.rows[caseID]
		r.State = ended
		f.rows[caseID] = r
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay, block)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseCase {
			t.Fatalf("%s, sent again: %+v %+v", ended, o, resp)
		}
	}
}
