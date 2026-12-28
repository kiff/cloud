package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Each case of the contract's checkouts.json goes through KIFF's real
// opening of a purchase: planque's block read under its label, Check,
// FromCheckout (VAT and the total) and the case's own Check (its delivery),
// as a relay's pay brings it. A block planque builds differently from what
// KIFF reads fails here and in planque's CI, never on a phone.
// Category: correctness
func TestEachContractCheckoutOpensOrIsRefusedAsItSays(t *testing.T) {
	file, err := contract.CheckoutVectors()
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("no checkout cases")
	}
	pending := map[string]bool{}
	for _, id := range file.Pending {
		pending[id] = true
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rule := mandate.PurchaseRule{Ways: []string{mandate.WayCardOnPage}, Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 1_000_000, PerDay: 5_000_000, PerHour: 100, PerDayCount: 100,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}
	for _, c := range file.Cases {
		t.Run(c.ID, func(t *testing.T) {
			if pending[c.ID] {
				t.Fatalf("%s is both a case and pending", c.ID)
			}
			var body map[string]any
			if err := json.Unmarshal(c.Block, &body); err != nil {
				t.Fatal(err)
			}
			ago := c.ReadAgo
			if ago == 0 {
				ago = 60
			}
			body["read_at"] = time.Now().UTC().Add(-time.Duration(ago) * time.Second).Format(time.RFC3339)
			label, _ := body["v"].(string)
			block := signUnder(t, key, label, body)
			f := &fakeOpener{rows: map[string]purchase.Row{}}
			r := rule
			r.Currency = file.CurrencyOf(c)
			a := file.CardDeliverTo
			r.DeliverTo = &mandate.DeliveryAddress{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Region: a.Region, Country: a.Country}
			h := &ProposalsHandler{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), tenants: noRuntime{},
				purchaseOpening: &purchaseOpening{cases: f, rules: currencyRules{r}, verify: checkoutVerifier(&key.PublicKey)}}
			// The pay is the vector's, never built from the block: the block must bind to it.
			p := file.PayOf(c)
			args, _ := json.Marshal(map[string]string{"url": p.URL, "ref": p.Ref, "planque_op": "op-pay"})
			pay := &permit.Request{Tool: purchase.ToolBrowsePay, Audience: "https://planque.example/mcp/t_vector/" + p.Grant, Arguments: args}
			prop := kiffproposal.ActionProposal{ID: "op-pay", ActorID: "agt_buy", ActionName: "browse_pay_web"}
			o, resp, stop := h.openPurchase(context.Background(), auth.Identity{Tenant: "t_vector", Subject: "agt_buy"}, prop, pay, block)
			switch c.Want.Outcome {
			case "opened":
				if stop || o == nil {
					t.Fatalf("want opened, got %v: %s", resp.Reasons, resp.Message)
				}
				got := o.row.Case
				if got.Price.Total != c.Want.Total {
					t.Fatalf("total %d, want %d", got.Price.Total, c.Want.Total)
				}
				if c.Want.TaxIncluded != nil && got.Price.TaxIncluded != *c.Want.TaxIncluded {
					t.Fatalf("tax included %v, want %v", got.Price.TaxIncluded, *c.Want.TaxIncluded)
				}
				if c.Want.Delivery != nil {
					w := *c.Want.Delivery
					d := got.Delivery
					if d.Name != w.Name || d.Line1 != w.Line1 || d.Line2 != w.Line2 || d.PostalCode != w.PostalCode || d.City != w.City || d.Region != w.Region || d.Country != w.Country {
						t.Fatalf("delivery %+v, want %+v", d, w)
					}
				}
			case "refused":
				if !stop || o != nil {
					t.Fatalf("want refused (%s), got opened: %+v", c.Want.Reason, o.row.Case.Price)
				}
				if len(resp.Reasons) != 1 || resp.Reasons[0] != c.Want.Reason {
					t.Fatalf("reasons %v, want %s (%s)", resp.Reasons, c.Want.Reason, resp.Message)
				}
				if c.Want.Says != "" && !strings.Contains(resp.Message, c.Want.Says) {
					t.Fatalf("message %q doesn't say %q", resp.Message, c.Want.Says)
				}
			default:
				t.Fatalf("outcome %q", c.Want.Outcome)
			}
		})
	}
}

// KIFF's checkout block is the contract's, field by field: the same JSON
// names, in the same order, of the same kinds. A field one side adds alone
// fails here before planque or KIFF sends or reads it.
// Category: correctness
func TestKIFFsCheckoutBlockIsTheContracts(t *testing.T) {
	for _, pair := range [][2]reflect.Type{
		{reflect.TypeOf(purchase.CheckoutBlock{}), reflect.TypeOf(contract.CheckoutBlock{})},
		{reflect.TypeOf(purchase.CheckoutLine{}), reflect.TypeOf(contract.CheckoutLine{})},
		{reflect.TypeOf(purchase.BlockMerchant{}), reflect.TypeOf(contract.BlockMerchant{})},
		{reflect.TypeOf(purchase.Address{}), reflect.TypeOf(contract.Address{})},
	} {
		if a, b := jsonShape(pair[0]), jsonShape(pair[1]); a != b {
			t.Fatalf("%s isn't the contract's %s:\n KIFF:     %s\n contract: %s", pair[0], pair[1], a, b)
		}
	}
	if purchase.CheckoutLabel != contract.CheckoutLabel || planqueCheckoutLabelV2 != contract.CheckoutLabelV2 {
		t.Fatal("the checkout labels differ")
	}
}

// currencyRules is a Card that buys in its rule's currency only, as KIFF
// looks one up by the checkout's currency: another currency finds none.
type currencyRules struct{ rule mandate.PurchaseRule }

func (c currencyRules) PurchaseRule(_ context.Context, _, _, _, cur string) (mandate.Mandate, int, mandate.PurchaseRule, []string, bool, error) {
	if cur != c.rule.Currency {
		return mandate.Mandate{}, 0, mandate.PurchaseRule{}, nil, false, nil
	}
	return fakeRules{&c.rule}.PurchaseRule(context.Background(), "", "", "", cur)
}

// jsonShape is a struct's JSON fields in order, each with its kind and a
// marker for each pointer (*) or slice ([]) around it: *bool isn't bool.
func jsonShape(t reflect.Type) string {
	var parts []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		k := f.Type
		wrap := ""
		for k.Kind() == reflect.Pointer || k.Kind() == reflect.Slice {
			if k.Kind() == reflect.Pointer {
				wrap += "*"
			} else {
				wrap += "[]"
			}
			k = k.Elem()
		}
		kind := wrap + k.Kind().String()
		if k.Kind() == reflect.Struct {
			kind = wrap + k.Name()
		}
		parts = append(parts, f.Tag.Get("json")+":"+kind)
	}
	return strings.Join(parts, " ")
}
