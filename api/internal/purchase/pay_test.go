package purchase

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
)

func payRow(now time.Time) Row {
	return Row{
		Case: Case{Tenant: "t_acme", CaseID: "pc_pay", Version: 2, Currency: "EUR", Price: Price{Total: 250},
			Merchant: Merchant{Site: "Shop.Example"}, Delivery: Address{Name: "A", Line1: "1 rue", PostalCode: "69001", City: "Lyon", Country: "FR"}},
		Digest: "sha256:abc", State: StateExecuting, LeaseHolder: "call_1", IssuedCard: "ic_1", ValidUntil: now.Add(10 * time.Minute),
	}
}

const payCheckout = `{"lines":[{"item":"Carnet","quantity":1,"price":"2.50"}],"total":"2.50","currency":"EUR"}`

// The pay's purchase argument is the case's, every field; one that differs
// in any field, or carries one more, is refused; so is any for a case not
// executing, past its time, or with no card.
func TestAPayCarriesExactlyItsCasesPurchase(t *testing.T) {
	now := time.Date(2026, 11, 29, 5, 0, 0, 0, time.UTC)
	r := payRow(now)
	p, err := PayArg(r, json.RawMessage(payCheckout), now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Lease.Host != "shop.example" || p.Lease.Amount != 250 || p.Lease.Holder != "call_1" || p.CardID != "ic_1" {
		t.Fatalf("built %+v", p)
	}
	good, _ := json.Marshal(p)
	if err := AllowsPay(r, json.RawMessage(payCheckout), good, now); err != nil {
		t.Fatalf("its own: %v", err)
	}
	// The checkout compared by value: other key order is the same checkout.
	reordered := strings.Replace(string(good), `{"lines":[{"item":"Carnet","quantity":1,"price":"2.50"}],"total":"2.50","currency":"EUR"}`,
		`{"currency":"EUR","total":"2.50","lines":[{"price":"2.50","quantity":1,"item":"Carnet"}]}`, 1)
	if err := AllowsPay(r, json.RawMessage(payCheckout), json.RawMessage(reordered), now); err != nil {
		t.Errorf("reordered checkout: %v", err)
	}
	for name, edit := range map[string]func(*PayPurchase){
		"another card":    func(p *PayPurchase) { p.CardID = "ic_other" },
		"another case":    func(p *PayPurchase) { p.Lease.Case = "pc_other" },
		"another amount":  func(p *PayPurchase) { p.Lease.Amount = 251 },
		"another host":    func(p *PayPurchase) { p.Lease.Host = "evil.example" },
		"another holder":  func(p *PayPurchase) { p.Lease.Holder = "call_2" },
		"another digest":  func(p *PayPurchase) { p.Lease.Digest = "sha256:def" },
		"another address": func(p *PayPurchase) { p.Delivery.City = "Paris" },
		"another total": func(p *PayPurchase) {
			p.Checkout = json.RawMessage(strings.Replace(payCheckout, `"total":"2.50"`, `"total":"0.50"`, 1))
		},
	} {
		q := p
		edit(&q)
		b, _ := json.Marshal(q)
		if err := AllowsPay(r, json.RawMessage(payCheckout), b, now); !errors.Is(err, ErrNotPayable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	extra := strings.Replace(string(good), `"card_id"`, `"amount_override":1,"card_id"`, 1)
	if err := AllowsPay(r, json.RawMessage(payCheckout), json.RawMessage(extra), now); !errors.Is(err, ErrNotPayable) {
		t.Errorf("a field more: %v", err)
	}
	for name, row := range map[string]func(Row) Row{
		"not executing": func(r Row) Row { r.State = StateApproved; return r },
		"past its time": func(r Row) Row { r.ValidUntil = now; return r },
		"no card":       func(r Row) Row { r.IssuedCard = ""; return r },
	} {
		if err := AllowsPay(row(r), json.RawMessage(payCheckout), good, now); !errors.Is(err, ErrNotPayable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := PayArg(r, nil, now); !errors.Is(err, ErrNotPayable) {
		t.Errorf("no checkout kept: %v", err)
	}
}

// CheckoutOf carries exactly the contract's pay checkout fields
// (contract.PayCheckoutFields), the ones planque's pay holds its kept read to
// field by field (30 Nov, a test purchase: tax_included was left out, and a
// page that stated its VAT was refused after the owner approved it). VAT
// included, on top, and unsaid (left out, as planque's read leaves it out).
func TestCheckoutOfCarriesExactlyTheContractsPayFields(t *testing.T) {
	yes, no := true, false
	for _, included := range []*bool{&yes, &no, nil} {
		b := CheckoutBlock{Lines: []CheckoutLine{}, Total: "2.50", Currency: "EUR", Shipping: "0.50", Tax: "0.42", TaxIncluded: included,
			Merchant: &BlockMerchant{}, Delivery: &Address{}, DeliveryConflict: true, StripeProfile: "p", StripeProfileFrom: "shop.example"}
		raw, err := CheckoutOf(b)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{}
		for _, f := range contract.PayCheckoutFields {
			want[f] = !(f == "tax_included" && included == nil)
		}
		for f, sent := range want {
			if _, ok := got[f]; ok != sent {
				t.Errorf("tax_included %v: %q sent %v, want %v, in %s", included, f, ok, sent, raw)
			}
		}
		for f := range got {
			if _, ok := want[f]; !ok {
				t.Errorf("CheckoutOf sends %q, which isn't one of the contract's pay fields", f)
			}
		}
		if included != nil && string(got["tax_included"]) != map[bool]string{true: "true", false: "false"}[*included] {
			t.Errorf("tax_included %v sent as %s", *included, got["tax_included"])
		}
	}
}
