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

// The case a pay opens says who buys from the Card (the owner's answer, and the invoice's name for a business) and
// who sells from KIFF's row for the checkout's site and country, never from the page or the taf. A Card with no answer
// and a shop with no row open a case with neither.
func TestAPurchaseCaseSaysWhoBuysFromTheCardAndWhoSellsFromTheRow(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	base := mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}},
		DeliverTo: &mandate.DeliveryAddress{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"},
		Invoice:   &mandate.PurchaseInvoice{Name: "Acme SAS", Address: mandate.DeliveryAddress{Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}}}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	thirty := 30
	row := purchase.Seller{LegalName: "Papeterie Lumière SARL", Notice: "https://papeterie-lumiere.example/mentions-legales",
		Terms: "https://papeterie-lumiere.example/cgv", ReturnsDays: &thirty, ReadOn: "2026-12-15"}
	run := func(r mandate.PurchaseRule, rows purchase.ShopRows) *openedCase {
		t.Helper()
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: bareRules{r}, verify: checkoutVerifier(&key.PublicKey), shops: rows}}
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil)))
		if stop || o == nil {
			t.Fatalf("refused %v %s", resp.Reasons, resp.Message)
		}
		return o
	}
	business := base
	business.As = mandate.BuysAsBusiness
	o := run(business, purchase.ShopRows{"papeterie-lumiere.example|FR": row})
	if b := o.row.Case.Buyer; b == nil || *b != (purchase.Buyer{As: purchase.BuyerBusiness, Company: "Acme SAS"}) {
		t.Fatalf("buyer %+v", b)
	}
	if s := o.row.Case.Seller; s == nil || s.LegalName != row.LegalName || s.Terms != row.Terms || s.ReturnsDays == nil || *s.ReturnsDays != 30 {
		t.Fatalf("seller %+v", s)
	}
	person := base
	person.As = mandate.BuysAsPerson
	if b := run(person, nil).row.Case.Buyer; b == nil || *b != (purchase.Buyer{As: purchase.BuyerPerson}) {
		t.Fatalf("a person: %+v", b)
	}
	if c := run(base, purchase.ShopRows{"other.example|FR": row}).row.Case; c.Buyer != nil || c.Seller != nil {
		t.Fatalf("no answer, no row for this shop: %+v %+v", c.Buyer, c.Seller)
	}
}
