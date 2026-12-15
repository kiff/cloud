package purchase

import (
	"errors"
	"testing"
)

var shopRow = &Seller{LegalName: "Papeterie Lumière SARL", Notice: "https://papeterie-lumiere.example/mentions-legales",
	Terms: "https://papeterie-lumiere.example/cgv", ReturnsDays: 30, ReadOn: "2026-12-15"}

// The case says who buys from the Card the owner signed, and who sells from the shop's row KIFF keeps: never from the
// checkout's words or the taf's.
func TestTheCaseCarriesTheCardsBuyerAndTheShopsRow(t *testing.T) {
	r := rule
	r.Buyer = &Buyer{As: BuyerBusiness, Company: "Acme SAS"}
	c, err := FromCheckout(Opening{Tenant: "t_acme", Agent: "agt_supplies", Seller: shopRow}, read(), r)
	if err != nil {
		t.Fatal(err)
	}
	if c.Buyer == nil || *c.Buyer != (Buyer{As: BuyerBusiness, Company: "Acme SAS"}) || c.Seller == nil || *c.Seller != *shopRow {
		t.Fatalf("buyer %+v seller %+v", c.Buyer, c.Seller)
	}
	// Both are signed: the digest moves with either.
	d1, _ := c.Digest()
	c.Seller.ReturnsDays = 14
	d2, _ := c.Digest()
	c.Seller.ReturnsDays, c.Buyer.As, c.Buyer.Company = 30, BuyerPerson, ""
	d3, _ := c.Digest()
	if d1 == d2 || d1 == d3 {
		t.Fatal("the digest doesn't cover the buyer and the seller")
	}
	// A Card with no answer and a shop with no row make a case with neither, which is a case as before.
	plain, err := FromCheckout(Opening{Tenant: "t_acme", Agent: "agt_supplies"}, read(), rule)
	if err != nil || plain.Buyer != nil || plain.Seller != nil {
		t.Fatalf("no answer, no row: %+v %v", plain, err)
	}
}

// A buyer is a person or a business, a business is named and a person isn't, and a shop's row has a legal name, its
// pages over https and a returns window KIFF can say.
func TestABuyerOrARowKIFFCantSayIsNoCase(t *testing.T) {
	for name, mutate := range map[string]func(*CardRule, *Seller){
		"neither a person nor a business": func(r *CardRule, _ *Seller) { r.Buyer = &Buyer{As: "consumer"} },
		"a business with no name":         func(r *CardRule, _ *Seller) { r.Buyer = &Buyer{As: BuyerBusiness} },
		"a person with a company":         func(r *CardRule, _ *Seller) { r.Buyer = &Buyer{As: BuyerPerson, Company: "Acme SAS"} },
		"a row with no legal name":        func(_ *CardRule, s *Seller) { s.LegalName = " " },
		"terms not over https":            func(_ *CardRule, s *Seller) { s.Terms = "http://papeterie-lumiere.example/cgv" },
		"a notice that isn't a page":      func(_ *CardRule, s *Seller) { s.Notice = "mentions légales" },
		"a negative returns window":       func(_ *CardRule, s *Seller) { s.ReturnsDays = -1 },
		"a returns window past a year":    func(_ *CardRule, s *Seller) { s.ReturnsDays = 366 },
	} {
		r, s := rule, *shopRow
		mutate(&r, &s)
		if _, err := FromCheckout(Opening{Tenant: "t", Agent: "a", Seller: &s}, read(), r); !errors.Is(err, ErrCase) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The Card's answer becomes the case's buyer: a person, or a business named by the invoice; no answer is none.
func TestTheCardsAnswerIsTheBuyer(t *testing.T) {
	if b := BuyerOf(BuyerPerson, "Acme SAS"); b == nil || *b != (Buyer{As: BuyerPerson}) {
		t.Fatalf("a person: %+v", b)
	}
	if b := BuyerOf(BuyerBusiness, " Acme SAS "); b == nil || *b != (Buyer{As: BuyerBusiness, Company: "Acme SAS"}) {
		t.Fatalf("a business: %+v", b)
	}
	if b := BuyerOf("", "Acme SAS"); b != nil {
		t.Fatalf("no answer: %+v", b)
	}
}

// A shop's row is found by its site and its country, as the checkout read them, and by nothing else.
func TestAShopsRowIsFoundBySiteAndCountry(t *testing.T) {
	rows := ShopRows{"papeterie-lumiere.example|FR": *shopRow}
	if s := rows.For("Papeterie-Lumiere.example", "fr"); s == nil || *s != *shopRow {
		t.Fatalf("found %+v", s)
	}
	for _, k := range [][2]string{{"papeterie-lumiere.example", "BE"}, {"www.papeterie-lumiere.example", "FR"}, {"lumiere.example", "FR"}} {
		if s := rows.For(k[0], k[1]); s != nil {
			t.Errorf("%v: found %+v", k, s)
		}
	}
	// The rows KIFF ships are each one it can say.
	for k, s := range DefaultShopRows() {
		if why := s.problem(); why != "" {
			t.Errorf("%s: %s", k, why)
		}
	}
}

// The order screen's four EU lines (design/purchase-companion-eu.md §0 and §3), each from the case alone: who buys, the
// seller's details from the shop's row, the shop's terms, and one withdrawal line, picked from who buys and the row,
// never assumed. Its title and its action say that it orders and pays.
func TestTheOrderScreenSaysWhoBuysTheSellerTheTermsAndTheWithdrawal(t *testing.T) {
	c, digest := contractCase(t)
	business := &Buyer{As: BuyerBusiness, Company: "Acme SAS"}
	person := &Buyer{As: BuyerPerson}
	row := func(days int) *Seller { s := *shopRow; s.ReturnsDays = days; return &s }
	for name, tc := range map[string]struct {
		buyer      *Buyer
		seller     *Seller
		as         string
		withdrawal string
	}{
		"a person, the shop gives more than 14 days": {person, row(30), "Bought as a person",
			"You can withdraw within 14 days of delivery. Papeterie Lumière gives 30 days."},
		"a person, the shop gives 14":    {person, row(14), "Bought as a person", "You can withdraw within 14 days of delivery."},
		"a person, no row":               {person, nil, "Bought as a person", "You can withdraw within 14 days of delivery."},
		"a business, the shop's returns": {business, row(30), "Bought as a business: Acme SAS", "Bought for Acme SAS: no legal right to withdraw. Papeterie Lumière's own returns: 30 days."},
		"a business, one day":            {business, row(1), "Bought as a business: Acme SAS", "Bought for Acme SAS: no legal right to withdraw. Papeterie Lumière's own returns: 1 day."},
		"a business, no returns":         {business, row(0), "Bought as a business: Acme SAS", "Bought for Acme SAS: no legal right to withdraw, and the shop takes no returns."},
		"a business, no row":             {business, nil, "Bought as a business: Acme SAS", "Bought for Acme SAS: no legal right to withdraw."},
		"not known who buys, the row":    {nil, row(30), "", "Returns and withdrawal: Papeterie Lumière's terms (30 days)."},
		"not known who buys, no row":     {nil, nil, "", "Returns and withdrawal: Papeterie Lumière's terms."},
		"not known who buys, no returns": {nil, row(0), "", "Returns and withdrawal: Papeterie Lumière's terms."},
	} {
		k := c
		k.Buyer, k.Seller = tc.buyer, tc.seller
		w := ApprovalOf(Row{Case: k, Digest: digest}).Words
		if w.BuyerAs != tc.as || w.Withdrawal != tc.withdrawal {
			t.Errorf("%s: as %q, withdrawal %q", name, w.BuyerAs, w.Withdrawal)
		}
		if w.Terms != "By approving, you order and accept Papeterie Lumière's terms of sale." {
			t.Errorf("%s: terms %q", name, w.Terms)
		}
		if w.Title != "Order and pay" || w.Prompt != "Order and pay €84.20" {
			t.Errorf("%s: title %q, prompt %q", name, w.Title, w.Prompt)
		}
		if tc.seller != nil {
			if w.SellerName != "Papeterie Lumière SARL" || w.SellerDetails != "Seller details" ||
				w.SellerDetailsURL != shopRow.Notice || w.TermsURL != shopRow.Terms {
				t.Errorf("%s: seller %q %q %q, terms %q", name, w.SellerName, w.SellerDetails, w.SellerDetailsURL, w.TermsURL)
			}
		} else if w.SellerName != "" || w.SellerDetails != "" || w.SellerDetailsURL != "" || w.TermsURL != "" {
			// With no row, KIFF names no seller and links no page it didn't read.
			t.Errorf("%s: a seller with no row: %+v", name, w)
		}
	}
}

// The new lines are in the reader's language, with the shop's and the company's names and the days as given.
func TestTheOrderScreensLinesAreInTheReadersLanguage(t *testing.T) {
	c, digest := contractCase(t)
	c.Buyer, c.Seller = &Buyer{As: BuyerBusiness, Company: "Acme SAS"}, shopRow
	de := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: "de"}).Words
	if de.Title != "Zahlungspflichtig bestellen" || de.Prompt != "Zahlungspflichtig bestellen: €84.20" ||
		de.BuyerAs != "Als Unternehmen gekauft: Acme SAS" || de.SellerDetails != "Angaben zum Verkäufer" ||
		de.Withdrawal != "Für Acme SAS gekauft: kein gesetzliches Widerrufsrecht. Eigene Rückgabe bei Papeterie Lumière: 30 Tage." {
		t.Fatalf("German: %+v", de)
	}
	c.Seller = &Seller{LegalName: "X", Notice: shopRow.Notice, Terms: shopRow.Terms, ReturnsDays: 1, ReadOn: "2026-12-15"}
	if pl := ApprovalWith(Row{Case: c, Digest: digest}, ApprovalExtra{Lang: "pl"}).Words; pl.Withdrawal !=
		"Kupione dla Acme SAS: brak ustawowego prawa odstąpienia. Własne zwroty Papeterie Lumière: 1 dzień." {
		t.Fatalf("Polish, one day: %q", pl.Withdrawal)
	}
}
