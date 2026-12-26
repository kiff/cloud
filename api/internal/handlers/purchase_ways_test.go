package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A pay through the hosted browser is a payment card made just for this order, on
// the shop's page: it opens only under a Card whose ways name that way. A
// Card that names none, or only others, holds the purchase for the owner's
// way, with the ways that fit, and makes no case and no card: never a step
// to a way the owner didn't allow (tafs's contracts/payment-ways.json).
func TestAPayTakesOnlyAWayTheCardAllows(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	block := signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", nil))
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	open := func(ways ...string) (*openedCase, proposalResponse, bool, *fakeOpener) {
		rule := &mandate.PurchaseRule{Ways: ways, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3,
			PerDayCount: 5, Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}}
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: fakeRules{rule}, verify: checkoutVerifier(&key.PublicKey)}}
		o, resp, stop := h.openPurchase(context.Background(), id, prop, pay, block)
		return o, resp, stop, f
	}

	// The Card allows it, first or after another way: the case opens.
	for _, ways := range [][]string{{mandate.WayCardOnPage}, {mandate.WayShopSystem, mandate.WayCardOnPage}, {mandate.WayChromeReady, mandate.WayCardOnPage}} {
		if o, resp, stop, _ := open(ways...); stop || o == nil {
			t.Fatalf("%v: %+v", ways, resp)
		}
	}
	// No way named, or each of the other ways alone: held for the owner's way,
	// with the ways that fit, and nothing opened.
	for _, ways := range [][]string{nil, {mandate.WayShopSystem}, {mandate.WayChromeReady}, {mandate.WayShopPage}, {mandate.WayShopSystem, mandate.WayShopPage}} {
		o, resp, stop, f := open(ways...)
		if !stop || o != nil || len(f.rows) != 0 || f.decided != nil {
			t.Fatalf("%v: opened %+v", ways, o)
		}
		if !slices.Equal(resp.Reasons, []string{reasonPurchaseNeedsWay}) || !slices.Equal(resp.WaysThatFit, []string{mandate.WayCardOnPage, mandate.WayShopPage}) {
			t.Fatalf("%v: %+v", ways, resp)
		}
		// The text the agent reads names each way in KIFF's own words, never
		// its id: the model repeats it to the person (the purchase proof's
		// try 3, Android 194: "card_on_page or shop_page"). The ids stay in
		// WaysThatFit.
		for _, way := range resp.WaysThatFit {
			if strings.Contains(resp.Message, way) {
				t.Fatalf("%v: the text names the way %q by its id: %q", ways, way, resp.Message)
			}
			if said := words.Of(words.EN).Cards.PayWays[way]; said == "" || !strings.Contains(resp.Message, said) {
				t.Fatalf("%v: the text doesn't say the way %q as %q: %q", ways, way, said, resp.Message)
			}
		}
	}
}
