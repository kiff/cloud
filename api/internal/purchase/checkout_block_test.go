package purchase

import (
	"errors"
	"testing"
	"time"
)

func v2Block(now time.Time) CheckoutBlock {
	total, scale, exp := int64(1200), 2, now.Add(14*time.Minute)
	return CheckoutBlock{V: CheckoutLabelV2, Tenant: "t1", Op: "op-pay", Grant: "grt_e2e", Site: "shop.example", URL: "https://shop.example/checkout",
		Ref: "c7", Lines: []CheckoutLine{{Item: "Notebook", Quantity: 2, Price: "12.00"}}, Total: "12.00", Currency: "EUR",
		ReadAt: now.Add(-time.Minute), TotalMinor: &total, Scale: &scale, SiteDomain: "shop.example", Expires: &exp, Nonce: "AAECAwQFBgcICQoLDA0ODw"}
}

// A v2 block carries its own amount at its currency's own scale, its page under its site's registrable domain, an
// expiry within a case's 15 minutes of its read and not passed, and a nonce of 16 bytes. A v1 block carries none of
// those fields, and keeps its own checks.
func TestAV2BlockCarriesItsOwnAmountExpiryAndNonce(t *testing.T) {
	now := time.Now()
	if err := v2Block(now).Check("t1", "op-pay", now); err != nil {
		t.Fatalf("a good v2 block: %v", err)
	}
	// A page on a subdomain of its site's domain holds.
	sub := v2Block(now)
	sub.Site, sub.URL = "www.shop.example", "https://www.shop.example/checkout"
	if err := sub.Check("t1", "op-pay", now); err != nil {
		t.Fatalf("a page under its site's domain: %v", err)
	}
	three, minus := 3, int64(-1)
	late, early, long := now.Add(-time.Second), now.Add(-2*time.Minute), now.Add(30*time.Minute)
	for name, edit := range map[string]func(*CheckoutBlock){
		"no total in minor units":      func(b *CheckoutBlock) { b.TotalMinor = nil },
		"a negative total":             func(b *CheckoutBlock) { b.TotalMinor = &minus },
		"another scale":                func(b *CheckoutBlock) { b.Scale = &three },
		"no scale":                     func(b *CheckoutBlock) { b.Scale = nil },
		"no expiry":                    func(b *CheckoutBlock) { b.Expires = nil },
		"expired":                      func(b *CheckoutBlock) { b.Expires = &late },
		"an expiry before its read":    func(b *CheckoutBlock) { b.Expires = &early },
		"an expiry past 15 minutes":    func(b *CheckoutBlock) { b.Expires = &long },
		"a short nonce":                func(b *CheckoutBlock) { b.Nonce = "AAECAwQFBgcICQoLDA0O" },
		"a nonce of 17 bytes' length":  func(b *CheckoutBlock) { b.Nonce = "AAECAwQFBgcICQoLDA0ODx" },
		"no nonce":                     func(b *CheckoutBlock) { b.Nonce = "" },
		"no site domain":               func(b *CheckoutBlock) { b.SiteDomain = "" },
		"an upper-case site domain":    func(b *CheckoutBlock) { b.SiteDomain = "Shop.example" },
		"a page off its site's domain": func(b *CheckoutBlock) { b.SiteDomain = "other.example" },
		"a look-alike domain":          func(b *CheckoutBlock) { b.Site, b.URL = "evilshop.example", "https://evilshop.example/checkout" },
		"a page off its site":          func(b *CheckoutBlock) { b.URL = "https://pay.shop.example/checkout" },
		"a page over http":             func(b *CheckoutBlock) { b.URL = "http://shop.example/checkout" },
		"a page with credentials":      func(b *CheckoutBlock) { b.URL = "https://u:p@shop.example/checkout" },
		"another account":              func(b *CheckoutBlock) { b.Tenant = "t2" },
		"another pay":                  func(b *CheckoutBlock) { b.Op = "op-other" },
		"a v1 block with v2's fields":  func(b *CheckoutBlock) { b.V = CheckoutLabel },
		"another label":                func(b *CheckoutBlock) { b.V = "planque/checkout/v3" },
	} {
		b := v2Block(now)
		edit(&b)
		if err := b.Check("t1", "op-pay", now); err == nil || !errors.Is(err, ErrBlock) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A yen block has no minor unit: scale 0.
	yen := v2Block(now)
	zero, n := 0, int64(1200)
	yen.Currency, yen.Scale, yen.TotalMinor, yen.Total, yen.Lines = "JPY", &zero, &n, "1200", []CheckoutLine{{Item: "Notebook", Quantity: 2, Price: "1200"}}
	if err := yen.Check("t1", "op-pay", now); err != nil {
		t.Fatalf("a yen block at scale 0: %v", err)
	}
	// A Kuwaiti dinar block's scale is 3, never 2; and until KIFF reads a three-decimal total, a dinar block is refused
	// even at its right scale. A currency KIFF doesn't know has no scale.
	kwd := v2Block(now)
	three, two, m := 3, 2, int64(12345)
	kwd.Currency, kwd.Scale, kwd.TotalMinor, kwd.Total, kwd.Shipping, kwd.Tax, kwd.Lines = "KWD", &three, &m, "12.345", "", "", []CheckoutLine{{Item: "Notebook", Quantity: 1, Price: "12.345"}}
	if Exponent("KWD") != 3 {
		t.Fatalf("KWD's scale: %d", Exponent("KWD"))
	}
	for _, scale := range []*int{&three, &two} {
		kwd.Scale = scale
		if err := kwd.Check("t1", "op-pay", now); !errors.Is(err, ErrBlock) {
			t.Fatalf("a dinar block at scale %d: %v", *scale, err)
		}
	}
	unknown := v2Block(now)
	unknown.Currency = "XXX"
	if err := unknown.Check("t1", "op-pay", now); !errors.Is(err, ErrBlock) {
		t.Fatalf("a block in a currency KIFF doesn't know: %v", err)
	}
	// A v1 block keeps its own checks.
	v1 := CheckoutBlock{V: CheckoutLabel, Tenant: "t1", Op: "op-pay", Site: "shop.example", Ref: "c7", ReadAt: now.Add(-time.Minute)}
	if err := v1.Check("t1", "op-pay", now); err != nil {
		t.Fatalf("a v1 block: %v", err)
	}
}

// A case is counted by the total planque signed in minor units: the total the page shows must be that same amount.
func TestACaseIsCountedByTheTotalSignedInMinorUnits(t *testing.T) {
	opening := Opening{Tenant: "t_acme", Agent: "agt_supplies", Checkout: "chk_7c1e", Request: "run_42.in", Payer: Payer{Kind: "company", ID: "t_acme"}}
	r := read()
	n := int64(8420)
	r.TotalMinor = &n
	if c, err := FromCheckout(opening, r, rule); err != nil || c.Price.Total != 8420 {
		t.Fatalf("a signed total equal to the page's: %v %+v", err, c.Price)
	}
	off := int64(842)
	r.TotalMinor = &off
	if _, err := FromCheckout(opening, r, rule); err == nil || !errors.Is(err, ErrCheckout) {
		t.Fatalf("a signed total off the page's: %v", err)
	}
	b := v2Block(time.Now())
	if got := b.Read().TotalMinor; got == nil || *got != 1200 {
		t.Fatalf("the read carries the signed total: %v", got)
	}
}

// The path is a token only where the shop's own site names its Stripe
// profile and planque says it can pay by token. A token that's off steps to
// a card fill, never stops (design/payment-route-choice.md, rule c).
func TestATokenThatsOffStepsToCardFill(t *testing.T) {
	for name, c := range map[string]struct {
		profile string
		tokens  bool
		want    string
	}{
		"a profile, tokens on":   {"profile_61RkZt0hLumiere", true, "token"},
		"a profile, tokens off":  {"profile_61RkZt0hLumiere", false, "card_fill"},
		"no profile, tokens on":  {"", true, "card_fill"},
		"no profile, tokens off": {"", false, "card_fill"},
	} {
		b := v2Block(time.Now())
		b.StripeProfile, b.StripeProfileFrom, b.Tokens = c.profile, b.Site, c.tokens
		if got := b.Read().Path; got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
