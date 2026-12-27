package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

type bareRules struct{ rule mandate.PurchaseRule }

func (b bareRules) PurchaseRule(context.Context, string, string, string, string) (mandate.Mandate, int, mandate.PurchaseRule, []string, bool, error) {
	return mandate.Mandate{ID: "card-buy", Location: "Europe/Paris"}, 3, b.rule, nil, true, nil
}

// Where a purchase is delivered is the owner's, signed on the Card: the
// page's shipping fields must be that address, field by field (case, accents
// and spaces folded; the country by its code or its exact name), line 2 too
// when the Card has one. Anything else is refused, nothing read is refused,
// a Card with no address buys nothing, and the case carries the Card's
// address, never the page's.
// Category: authority
// Attack: a page's shipping fields (or a hidden set beside them) send the owner's purchase to another address
func TestAPurchaseIsDeliveredOnlyToTheCardsAddress(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := auth.Identity{Tenant: "t1", Subject: "agt_buy"}
	prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
	rule := mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 10000, PerDay: 50000, PerHour: 3, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}, PriceRule: &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}},
		DeliverTo: &mandate.DeliveryAddress{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}}
	pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t1/g_web",
		Arguments: json.RawMessage(`{"url":"https://papeterie-lumiere.example/checkout","ref":"c7","planque_op":"op-pay"}`)}
	run := func(r mandate.PurchaseRule, edit func(map[string]any)) (*openedCase, proposalResponse, bool) {
		f := &fakeOpener{rows: map[string]purchase.Row{}}
		h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
			purchaseOpening: &purchaseOpening{cases: f, rules: bareRules{r}, verify: checkoutVerifier(&key.PublicKey)}}
		return h.openPurchase(context.Background(), id, prop, pay, signUnder(t, key, planqueCheckoutLabel, checkoutBody("t1", "op-pay", edit)))
	}
	addr := func(a map[string]any) func(map[string]any) { return func(b map[string]any) { b["delivery"] = a } }

	for name, edit := range map[string]func(map[string]any){
		"the same address":                         nil,
		"case, accents and spaces folded":          addr(map[string]any{"name": "ACME", "line1": "12  RUE DES LILAS", "postal_code": "69003", "city": "LYON", "country": "fr"}),
		"the country by its exact name in English": addr(map[string]any{"line1": "12 rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "France"}),
		"the country by its exact name in German":  addr(map[string]any{"line1": "12 rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "Frankreich"}),
		"a line 2 the Card doesn't have":           addr(map[string]any{"line1": "12 rue des Lilas", "line2": "Bât. B", "postal_code": "69003", "city": "Lyon", "country": "FR"}),
	} {
		o, resp, stop := run(rule, edit)
		if stop || o == nil {
			t.Fatalf("%s: refused %v %s", name, resp.Reasons, resp.Message)
		}
		if d := o.row.Case.Delivery; d.Name != "Acme SAS" || d.Line1 != "12 rue des Lilas" || d.Line2 != "" || d.City != "Lyon" || d.Country != "FR" {
			t.Fatalf("%s: the case carries %+v, not the Card's address", name, d)
		}
	}

	withLine2 := rule
	withLine2.DeliverTo = &mandate.DeliveryAddress{Line1: "12 rue des Lilas", Line2: "Bât. B", PostalCode: "69003", City: "Lyon", Country: "FR"}
	for name, c := range map[string]struct {
		rule mandate.PurchaseRule
		edit func(map[string]any)
		want string
	}{
		"another street":                  {rule, addr(map[string]any{"line1": "1 Other Street", "postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDelivery},
		"another postal code":             {rule, addr(map[string]any{"line1": "12 rue des Lilas", "postal_code": "69007", "city": "Lyon", "country": "FR"}), reasonPurchaseDelivery},
		"another country":                 {rule, addr(map[string]any{"line1": "12 rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "BE"}), reasonPurchaseDelivery},
		"another line 2 than the Card's":  {withLine2, addr(map[string]any{"line1": "12 rue des Lilas", "line2": "Bât. C", "postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDelivery},
		"no line 2 when the Card has one": {withLine2, nil, reasonPurchaseDelivery},
		"the form's fields disagree":      {rule, func(b map[string]any) { b["delivery_conflict"] = true; delete(b, "delivery") }, reasonPurchaseDelivery},
		"no address read (text only)":     {rule, func(b map[string]any) { delete(b, "delivery") }, reasonPurchaseDeliveryUnread},
		"a country that's no exact name":  {rule, addr(map[string]any{"line1": "12 rue des Lilas", "postal_code": "69003", "city": "Lyon", "country": "Fra"}), reasonPurchaseDeliveryUnread},
		"a Card with no address":          {func() mandate.PurchaseRule { r := rule; r.DeliverTo = nil; return r }(), nil, reasonPurchaseDeliveryUnset},
		// Marks or invisible characters that a fold would drop, hiding what follows the street: no
		// address read, cut or not.
		"a street padded with combining marks": {rule, addr(map[string]any{"line1": "12 rue des Lilas" + strings.Repeat("\u0301", 104) + ", c/o Someone Else, 1 avenue Foch",
			"postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDeliveryUnread},
		"the same, cut at 120 characters": {rule, addr(map[string]any{"line1": string([]rune("12 rue des Lilas" + strings.Repeat("\u0301", 104) + ", c/o Someone Else")[:120]),
			"postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDeliveryUnread},
		"a street padded with next-line characters": {rule, addr(map[string]any{"line1": "12 rue des Lilas" + strings.Repeat("\u0085", 104) + ", c/o Someone Else, 1 avenue Foch",
			"postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDeliveryUnread},
		"a zero-width character":      {rule, addr(map[string]any{"line1": "12 rue des\u200bLilas", "postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDeliveryUnread},
		"two marks on one letter":     {rule, addr(map[string]any{"line1": "12 rue des Li\u0301\u0301las", "postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDelivery},
		"a field over 200 characters": {rule, addr(map[string]any{"line1": "12 rue des Lilas " + strings.Repeat("x", 200), "postal_code": "69003", "city": "Lyon", "country": "FR"}), reasonPurchaseDeliveryUnread},
	} {
		o, resp, stop := run(c.rule, c.edit)
		if !stop || o != nil || len(resp.Reasons) != 1 || resp.Reasons[0] != c.want {
			t.Fatalf("%s: want %s, got %v (%s)", name, c.want, resp.Reasons, resp.Message)
		}
	}

	// A Card with more addresses (the buying profile): the page may ship to
	// any one, and the case carries the one it matched, as the Card has it.
	more := rule
	more.DeliverAlso = []mandate.DeliveryAddress{{Line1: "4 Narva mnt", PostalCode: "10117", City: "Tallinn", Country: "EE"}}
	for name, c := range map[string]struct {
		edit func(map[string]any)
		city string
	}{
		"the first address": {nil, "Lyon"},
		"the other address": {addr(map[string]any{"line1": "4 NARVA MNT", "postal_code": "10117", "city": "tallinn", "country": "EE"}), "Tallinn"},
	} {
		o, resp, stop := run(more, c.edit)
		if stop || o == nil {
			t.Fatalf("%s: refused %v %s", name, resp.Reasons, resp.Message)
		}
		if d := o.row.Case.Delivery; d.City != c.city || (c.city == "Tallinn" && d.Line1 != "4 Narva mnt") {
			t.Fatalf("%s: the case carries %+v", name, d)
		}
	}
	if o, resp, stop := run(more, addr(map[string]any{"line1": "1 Other Street", "postal_code": "10117", "city": "Tallinn", "country": "EE"})); !stop || o != nil ||
		len(resp.Reasons) != 1 || resp.Reasons[0] != reasonPurchaseDelivery {
		t.Fatalf("an address on neither: %v (%s)", resp.Reasons, resp.Message)
	}
}
