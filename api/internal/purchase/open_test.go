package purchase

import (
	"errors"
	"testing"
)

func read() CheckoutRead {
	return CheckoutRead{Site: "papeterie-lumiere.example", Name: "Papeterie Lumière", Country: "fr", Currency: "eur", Path: "token",
		StripeProfile: "profile_61RkZt0hLumiere", StripeProfileFrom: "papeterie-lumiere.example",
		Lines:    []CheckoutLine{{Item: "A4 paper, 80 g, 5 reams", Quantity: 2, Price: "59.80"}, {Item: "Ballpoint pens, blue, box of 50", Quantity: 1, Price: "14,90"}},
		Shipping: "9.50", Total: "84.20",
		Delivery: Address{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}}
}

var rule = CardRule{Card: CardRef{ID: "card_9f2c", Version: 4}, Mode: "ask_each_time",
	Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}, PriceRule: &PriceRule{UpTo: 200, For: []string{"shipping"}}}

// A case is built from the relay's read alone: its amounts in minor units,
// its maximum the total plus the Card's rule, its card capped there in the
// Card's categories, and its shop matched by name.
func TestACaseIsBuiltFromTheCheckoutRead(t *testing.T) {
	c, err := FromCheckout(Opening{Tenant: "t_acme", Agent: "agt_supplies", Checkout: "chk_7c1e", Request: "run_42.in", Payer: Payer{Kind: "company", ID: "t_acme"}}, read(), rule)
	if err != nil {
		t.Fatal(err)
	}
	if c.Price.Total != 8420 || c.Price.Lines != 7470 || c.Price.Shipping != 950 || c.Price.Max != 8620 || c.Grant.Cap != 8620 || c.Currency != "EUR" ||
		c.Merchant.Match.NameKey != "papeterielumiere" || c.Merchant.StripeProfile != "profile_61RkZt0hLumiere" || c.Merchant.Country != "FR" || c.Lines[1].Amount != 1490 || c.Version != 1 {
		t.Fatalf("case %+v", c)
	}
	if _, err := c.Digest(); err != nil {
		t.Fatal(err)
	}
}

func TestACheckoutThatDoesntAddUpIsNoCase(t *testing.T) {
	for name, mutate := range map[string]func(*CheckoutRead){
		"a total off its parts": func(r *CheckoutRead) { r.Total = "84.21" },
		"three decimals":        func(r *CheckoutRead) { r.Total = "84.200" },
		"a negative price":      func(r *CheckoutRead) { r.Lines[0].Price = "-59.80" },
		"no address":            func(r *CheckoutRead) { r.Delivery.Line1 = "" },
		"no path":               func(r *CheckoutRead) { r.Path = "none" },
		"a word for a price":    func(r *CheckoutRead) { r.Shipping = "free" },
		// The seller's profile is the shop's own claim: only one read on
		// the checkout's own site counts, and a token needs one.
		"a profile read on another site": func(r *CheckoutRead) { r.StripeProfileFrom = "evil.example" },
		"a look-alike site":              func(r *CheckoutRead) { r.StripeProfileFrom = "papeterie-lumiere.example.evil.example" },
		"a host under the site":          func(r *CheckoutRead) { r.StripeProfileFrom = "pay.papeterie-lumiere.example" },
		"a free line":                    func(r *CheckoutRead) { r.Lines[0].Price = "0.00" },
		"a token with no profile":        func(r *CheckoutRead) { r.StripeProfile = "" },
		"a profile that isn't one":       func(r *CheckoutRead) { r.StripeProfile = "acct_123" },
	} {
		r := read()
		r.Lines = append([]CheckoutLine(nil), r.Lines...)
		mutate(&r)
		if _, err := FromCheckout(Opening{Tenant: "t", Agent: "a"}, r, rule); err == nil {
			t.Errorf("%s: built", name)
		} else if !errors.Is(err, ErrCheckout) && !errors.Is(err, ErrCase) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if v, err := MinorUnits("1200", "JPY"); err != nil || v != 1200 {
		t.Fatalf("yen: %d %v", v, err)
	}
	if _, err := MinorUnits("12.5", "JPY"); err == nil {
		t.Fatal("yen with decimals")
	}
}

// A page's amount is read at its currency's ISO 4217 exponent: never more decimals than the currency has, nothing at
// all in a currency KIFF doesn't know, and nothing yet in a currency with three decimals or more, whose "1,234" may
// be a thousand grouped or one and change.
// Category: authority
// Attack: a total in Kuwaiti dinars read at two decimals, ten times too small, or a grouped "1,234" read as one dinar
// and change, a thousand times too small; or a total in a made-up currency counted at a guessed one
func TestAnAmountIsReadAtItsCurrencysExponent(t *testing.T) {
	for _, c := range []struct {
		amount, cur string
		want        int64
	}{
		{"1200", "JPY", 1200}, {"84.20", "EUR", 8420}, {"84,2", "EUR", 8420}, {"84", "EUR", 8400},
		{"1,23", "EUR", 123}, {"1,2", "EUR", 120},
	} {
		if v, err := MinorUnits(c.amount, c.cur); err != nil || v != c.want {
			t.Errorf("%s %s: %d %v, want %d", c.amount, c.cur, v, err, c.want)
		}
	}
	for _, c := range [][2]string{{"12.5", "JPY"}, {"84.201", "EUR"}, {"12.3456", "KWD"}, {"1.23456", "CLF"}, {"84.20", "XXX"}, {"84.20", "BGN"}, {"84.20", ""},
		{"1,234", "EUR"},
		// Three decimals or more, with a comma, a point or neither: not read from text yet.
		{"1,234", "KWD"}, {"1.234", "KWD"}, {"12", "KWD"}, {"12.345", "BHD"}, {"12.345", "JOD"}, {"12.345", "OMR"},
		{"12,345", "TND"}, {"12.345", "TND"}, {"12.345", "IQD"}, {"12.345", "LYD"}, {"1.2345", "CLF"}, {"1", "UYW"}} {
		if v, err := MinorUnits(c[0], c[1]); err == nil {
			t.Errorf("%s %s read, as %d", c[0], c[1], v)
		}
	}
}

// Invariant: a checkout's tax is in its total or on top of it as its figures say, exactly, and the page's own word on
// it must agree; a taxed page that doesn't say is never read
// Category: money
// Attack: an EU checkout with VAT included (lines 2.50, VAT 0.42, total 2.50) refused as if the VAT were added; or a
// page that claims "VAT included" while its figures only add up with the VAT on top, so the owner reads an inclusion the
// figures don't support; or a taxed page that says nothing, guessed one way or the other
// Refused: taxIncluded reads it from the figures alone, exactly; the page's word must agree; unknown is read only with
// no tax; the case records which, its own check holds it, and the hold says "VAT included" or "+ VAT"
func TestATaxedCheckoutIsReadAsItsFiguresSay(t *testing.T) {
	yes, no := true, false
	pens := func(lines, ship, tax, total string, said *bool) CheckoutRead {
		r := read()
		r.Lines = []CheckoutLine{{Item: "Ballpoint pens, blue", Quantity: 2, Price: lines}}
		r.Shipping, r.Tax, r.Total, r.TaxIncluded = ship, tax, total, said
		return r
	}
	open := func(r CheckoutRead) (Case, error) {
		return FromCheckout(Opening{Tenant: "t_acme", Agent: "agt_supplies", Checkout: "chk_7c1e", Request: "run_42.in", Payer: Payer{Kind: "company", ID: "t_acme"}}, r, rule)
	}
	for name, c := range map[string]struct {
		read     CheckoutRead
		included bool
		charge   string
	}{
		"VAT included, said so (the test shop's /pay)": {pens("2.50", "0.00", "0.42", "2.50", &yes), true, "VAT included"},
		"VAT on top, said so":                          {pens("2.50", "0.00", "0.50", "3.00", &no), false, "+ VAT"},
		"no tax, nothing said":                         {pens("2.50", "0.00", "", "2.50", nil), false, ""},
		"no tax, said included":                        {pens("2.50", "0.50", "0.00", "3.00", &yes), false, ""},
	} {
		got, err := open(c.read)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Price.TaxIncluded != c.included || got.Price.Total != MustMinor(t, c.read.Total) {
			t.Errorf("%s: price %+v", name, got.Price)
		}
		var charge string
		for _, l := range ApprovalOf(Row{Case: got}).Words.Charges {
			if l.Name == "VAT included" || l.Name == "+ VAT" {
				charge = l.Name
			}
		}
		if charge != c.charge {
			t.Errorf("%s: the hold says %q, want %q", name, charge, c.charge)
		}
	}
	for name, r := range map[string]CheckoutRead{
		"taxed, nothing said":                        pens("2.50", "0.00", "0.42", "2.50", nil),
		"said included, adds up only on top":         pens("2.50", "0.00", "0.50", "3.00", &yes),
		"said on top, adds up only included":         pens("2.50", "0.00", "0.42", "2.50", &no),
		"adds up neither way, said included":         pens("2.50", "0.00", "0.42", "2.70", &yes),
		"adds up neither way, said on top":           pens("2.50", "0.00", "0.42", "2.70", &no),
		"no tax, a total off its lines and shipping": pens("2.50", "0.00", "", "2.51", nil),
	} {
		if _, err := open(r); !errors.Is(err, ErrCheckout) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The case's own check holds the same: a case saying tax included is its lines and shipping; never with no tax.
	c, err := open(pens("2.50", "0.00", "0.42", "2.50", &yes))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(); err != nil {
		t.Fatalf("an included case: %v", err)
	}
	for name, mutate := range map[string]func(*Case){
		"included, but the total adds the tax": func(c *Case) { c.Price.Total, c.Price.Max, c.Grant.Cap = 292, 292, 292 },
		"included with no tax":                 func(c *Case) { c.Price.Tax = 0 },
		"on top, but the total omits the tax":  func(c *Case) { c.Price.TaxIncluded = false },
	} {
		bent := c
		bent.Price = c.Price
		mutate(&bent)
		if err := bent.Check(); !errors.Is(err, ErrCase) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func MustMinor(t *testing.T, s string) int64 {
	t.Helper()
	v, err := MinorUnits(s, "EUR")
	if err != nil {
		t.Fatal(err)
	}
	return v
}
