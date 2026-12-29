package mandate_test

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

func buying(rule mandate.PurchaseRule) mandate.Grant {
	return mandate.Grant{Action: "buy", Opens: []mandate.Opening{{Class: "money"}}, Purchase: &rule}
}

var within = mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 5000, PerDay: 20000, PerHour: 3, PerDayCount: 10,
	Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}

// A purchase rule opens money, names its currency and categories, and, to
// buy within limits, a total, or a per-purchase limit and a count, so a loop
// of small buys can't run on.
func TestAPurchaseRuleIsOnlyOneKIFFCanKeep(t *testing.T) {
	if err := mandate.ValidatePurchaseForTest("buy", buying(within)); err != nil {
		t.Fatal(err)
	}
	ask := mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", Categories: within.Categories}
	if err := mandate.ValidatePurchaseForTest("buy", buying(ask)); err != nil {
		t.Fatalf("asking each time: %v", err)
	}
	noMoney := buying(within)
	noMoney.Opens = nil
	for name, g := range map[string]mandate.Grant{
		"money not opened":        noMoney,
		"no total and no count":   buying(func() mandate.PurchaseRule { r := within; r.PerDay, r.PerHour, r.PerDayCount = 0, 0, 0; return r }()),
		"a count and no figure":   buying(func() mandate.PurchaseRule { r := within; r.PerDay, r.PerPurchase, r.PerDayCount = 0, 0, 3; return r }()),
		"a purchase over the day": buying(func() mandate.PurchaseRule { r := within; r.PerPurchase = 30000; return r }()),
		"no category":             buying(func() mandate.PurchaseRule { r := within; r.Categories = nil; return r }()),
		"another mode":            buying(func() mandate.PurchaseRule { r := within; r.Mode = "always"; return r }()),
		"a currency name":         buying(func() mandate.PurchaseRule { r := within; r.Currency = "euro"; return r }()),
		"a shop's shared domain":  buying(func() mandate.PurchaseRule { r := within; r.Shops = []string{"myshopify.com"}; return r }()),
		"a blank shop":            buying(func() mandate.PurchaseRule { r := within; r.Shops = []string{""}; return r }()),
		"a shop with a port":      buying(func() mandate.PurchaseRule { r := within; r.Shops = []string{"stationer.example:8443"}; return r }()),
		"a shop's whole address": buying(func() mandate.PurchaseRule {
			r := within
			r.Shops = []string{"https://stationer.example/pens"}
			return r
		}()),
		"a shop twice": buying(func() mandate.PurchaseRule {
			r := within
			r.Shops = []string{"stationer.example", "stationer.example"}
			return r
		}()),
		"an empty price rule": buying(func() mandate.PurchaseRule {
			r := within
			r.PriceRule = &mandate.PurchasePriceRule{}
			return r
		}()),
		"an address with no street": buying(func() mandate.PurchaseRule {
			r := within
			r.DeliverTo = &mandate.DeliveryAddress{PostalCode: "69003", City: "Lyon", Country: "FR"}
			return r
		}()),
		"an address with an invisible character": buying(func() mandate.PurchaseRule {
			r := within
			r.DeliverTo = &mandate.DeliveryAddress{Line1: "12 rue des\u200bLilas", PostalCode: "69003", City: "Lyon", Country: "FR"}
			return r
		}()),
		"an address's country by name": buying(func() mandate.PurchaseRule {
			r := within
			r.DeliverTo = &mandate.DeliveryAddress{Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "France"}
			return r
		}()),
	} {
		if err := mandate.ValidatePurchaseForTest("buy", g); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	named := within
	named.Shops = []string{"stationer.example", "pens.myshopify.com"}
	if err := mandate.ValidatePurchaseForTest("buy", buying(named)); err != nil {
		t.Fatalf("its shops: %v", err)
	}
	addressed := within
	addressed.DeliverTo = &mandate.DeliveryAddress{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}
	if err := mandate.ValidatePurchaseForTest("buy", buying(addressed)); err != nil {
		t.Fatalf("a whole address: %v", err)
	}
}

// Loosening a purchase rule widens the Card, so it goes through the owner's
// approval; tightening it doesn't.
func TestLooseningAPurchaseRuleWidensTheCard(t *testing.T) {
	card := func(rule *mandate.PurchaseRule) mandate.Mandate {
		m := spendMandate(500000)
		m.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
		m.Grants[0].Purchase = rule
		return m
	}
	ask := within
	ask.Mode = mandate.PurchaseAskEachTime
	cur := card(&ask)
	for name, tc := range map[string]struct {
		rule *mandate.PurchaseRule
		word string
	}{
		"asking turned into within limits": {&within, "without asking you"},
		"a total that refused, and now asks": {func() *mandate.PurchaseRule {
			r := ask
			r.Mode, r.AloneUpTo = mandate.PurchaseAsksAbove, 3000
			return &r
		}(), "ask you past its limits, where it was refused"},
		"an address added": {func() *mandate.PurchaseRule {
			r := ask
			r.DeliverTo = &mandate.DeliveryAddress{Line1: "1 Other Street", PostalCode: "75001", City: "Paris", Country: "FR"}
			return &r
		}(), "to a new address"},
		"a day raised":    {func() *mandate.PurchaseRule { r := ask; r.PerDay = 30000; return &r }(), "a day"},
		"a count removed": {func() *mandate.PurchaseRule { r := ask; r.PerHour = 0; return &r }(), "purchases an hour"},
		"a category added": {func() *mandate.PurchaseRule {
			r := ask
			r.Categories = append([]string{"book_stores"}, r.Categories...)
			return &r
		}(), "book_stores"},
		"a price rule added": {func() *mandate.PurchaseRule {
			r := ask
			r.PriceRule = &mandate.PurchasePriceRule{UpTo: 200, For: []string{"shipping"}}
			return &r
		}(), "200 more"},
		"another currency": {func() *mandate.PurchaseRule { r := ask; r.Currency = "GBP"; return &r }(), "GBP"},
		"a way to pay added": {func() *mandate.PurchaseRule {
			r := ask
			r.Ways = []string{mandate.WayCardOnPage, mandate.WayChromeReady}
			return &r
		}(), "ready in your Chrome, and you pay with your own card"},
	} {
		ws := mandate.Widens(&cur, card(tc.rule))
		found := false
		for _, w := range ws {
			if w.Kind == "purchase" && strings.Contains(w.Words, tc.word) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: %+v", name, ws)
		}
	}
	if ws := mandate.Widens(&cur, card(nil)); len(ws) != 0 {
		t.Errorf("buying removed: %+v", ws)
	}
	tighter := ask
	tighter.PerDay = 10000
	if ws := mandate.Widens(&cur, card(&tighter)); len(ws) != 0 {
		t.Errorf("a day lowered: %+v", ws)
	}
	none := card(nil)
	if ws := mandate.Widens(&none, cur); len(ws) == 0 || !strings.Contains(ws[len(ws)-1].Words, "buy") {
		t.Errorf("buying added: %+v", ws)
	}
}

var (
	lyon    = mandate.DeliveryAddress{Name: "Acme SAS", Line1: "12 rue des Lilas", PostalCode: "69003", City: "Lyon", Country: "FR"}
	paris   = mandate.DeliveryAddress{Line1: "1 Other Street", PostalCode: "75001", City: "Paris", Country: "FR"}
	tallinn = mandate.DeliveryAddress{Line1: "4 Narva mnt", PostalCode: "10117", City: "Tallinn", Country: "EE"}
)

// The buying profile on a Card (tafs's vectors/buying-profile.json): up to five
// addresses, each once, who orders are for and what invoices say, each one the
// owner can read and nothing else.
func TestAPurchaseRuleCarriesTheBuyingProfile(t *testing.T) {
	whole := within
	whole.DeliverTo = &lyon
	whole.DeliverAlso = []mandate.DeliveryAddress{paris}
	whole.Buyer = &mandate.PurchaseBuyer{Name: "Ana Lind", Email: "orders@example.com", Phone: "+33612345678"}
	whole.Invoice = &mandate.PurchaseInvoice{Name: "Acme OÜ", Address: tallinn, VATNumber: "EE101234567"}
	if err := mandate.ValidatePurchaseForTest("buy", buying(whole)); err != nil {
		t.Fatal(err)
	}
	if got := whole.Addresses(); len(got) != 2 || got[0] != lyon || got[1] != paris {
		t.Errorf("addresses: %+v", got)
	}
	with := func(f func(r *mandate.PurchaseRule)) mandate.Grant { r := whole; f(&r); return buying(r) }
	for name, g := range map[string]mandate.Grant{
		"more addresses with none first": with(func(r *mandate.PurchaseRule) { r.DeliverTo = nil }),
		"six addresses": with(func(r *mandate.PurchaseRule) {
			r.DeliverAlso = nil
			for _, c := range []string{"A", "B", "C", "D", "E"} {
				a := paris
				a.Line2 = c
				r.DeliverAlso = append(r.DeliverAlso, a)
			}
		}),
		"the first address again": with(func(r *mandate.PurchaseRule) { r.DeliverAlso = []mandate.DeliveryAddress{lyon} }),
		"an address twice":        with(func(r *mandate.PurchaseRule) { r.DeliverAlso = []mandate.DeliveryAddress{paris, paris} }),
		"another address no city": with(func(r *mandate.PurchaseRule) {
			r.DeliverAlso = []mandate.DeliveryAddress{{Line1: "x", PostalCode: "1", Country: "FR"}}
		}),
		"a buyer with no name": with(func(r *mandate.PurchaseRule) { r.Buyer = &mandate.PurchaseBuyer{Email: "orders@example.com"} }),
		"a buyer's hidden name": with(func(r *mandate.PurchaseRule) {
			r.Buyer = &mandate.PurchaseBuyer{Name: "Ana​Lind", Email: "orders@example.com"}
		}),
		"a hidden character in the email": with(func(r *mandate.PurchaseRule) {
			r.Buyer = &mandate.PurchaseBuyer{Name: "Ana", Email: "orders@exa\u200bmple.com"}
		}),
		"an email that isn't one": with(func(r *mandate.PurchaseRule) {
			r.Buyer = &mandate.PurchaseBuyer{Name: "Ana", Email: "orders at example.com"}
		}),
		"a local phone": with(func(r *mandate.PurchaseRule) {
			r.Buyer = &mandate.PurchaseBuyer{Name: "Ana", Email: "a@example.com", Phone: "0612345678"}
		}),
		"an invoice with no name": with(func(r *mandate.PurchaseRule) { r.Invoice = &mandate.PurchaseInvoice{Address: tallinn} }),
		"an invoice with no street": with(func(r *mandate.PurchaseRule) {
			r.Invoice = &mandate.PurchaseInvoice{Name: "Acme", Address: mandate.DeliveryAddress{PostalCode: "1", City: "x", Country: "EE"}}
		}),
		"a VAT number with no country": with(func(r *mandate.PurchaseRule) {
			r.Invoice = &mandate.PurchaseInvoice{Name: "Acme", Address: tallinn, VATNumber: "101234567"}
		}),
	} {
		if err := mandate.ValidatePurchaseForTest("buy", g); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Each part of the profile is the owner's to sign: an address added, the
// buyer or the invoice changed each lists, and the same profile lists nothing.
func TestChangingTheBuyingProfileIsSigned(t *testing.T) {
	card := func(rule mandate.PurchaseRule) mandate.Mandate {
		m := spendMandate(500000)
		m.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
		m.Grants[0].Purchase = &rule
		return m
	}
	base := within
	base.DeliverTo = &lyon
	base.DeliverAlso = []mandate.DeliveryAddress{paris}
	base.Shops = []string{"stationer.example", "paper.example"}
	base.Buyer = &mandate.PurchaseBuyer{Name: "Ana Lind", Email: "orders@example.com"}
	base.Invoice = &mandate.PurchaseInvoice{Name: "Acme OÜ", Address: tallinn, VATNumber: "EE101234567"}
	cur := card(base)
	for name, tc := range map[string]struct {
		change func(r *mandate.PurchaseRule)
		word   string
	}{
		"an address added":   {func(r *mandate.PurchaseRule) { r.DeliverAlso = []mandate.DeliveryAddress{paris, tallinn} }, "to a new address"},
		"a shop added":       {func(r *mandate.PurchaseRule) { r.Shops = []string{"stationer.example", "paper.example", "ink.example"} }, "to a new shop: ink.example"},
		"a shop swapped":     {func(r *mandate.PurchaseRule) { r.Shops = []string{"ink.example"} }, "to a new shop: ink.example"},
		"a wider shop":       {func(r *mandate.PurchaseRule) { r.Shops = []string{"example.com"} }, "to a new shop: example.com"},
		"an address swapped": {func(r *mandate.PurchaseRule) { r.DeliverAlso = []mandate.DeliveryAddress{tallinn} }, "to a new address"},
		"the buyer's email": {func(r *mandate.PurchaseRule) {
			r.Buyer = &mandate.PurchaseBuyer{Name: "Ana Lind", Email: "me@example.com"}
		}, "in the name of"},
		"the VAT number": {func(r *mandate.PurchaseRule) { i := *r.Invoice; i.VATNumber = "EE109999999"; r.Invoice = &i }, "invoices say"},
	} {
		next := base
		tc.change(&next)
		found := false
		for _, w := range mandate.Widens(&cur, card(next)) {
			if w.Kind == "purchase" && strings.Contains(w.Words, tc.word) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: not listed", name)
		}
	}
	same := base
	same.DeliverTo, same.DeliverAlso = &paris, []mandate.DeliveryAddress{lyon}
	if ws := mandate.Widens(&cur, card(same)); len(ws) != 0 {
		t.Errorf("the same addresses in another order: %+v", ws)
	}
	narrower := base
	narrower.Shops = []string{"checkout.stationer.example"}
	if ws := mandate.Widens(&cur, card(narrower)); len(ws) != 0 {
		t.Errorf("a shop taken off, and one under a shop that's there: %+v", ws)
	}
	fewer := base
	fewer.DeliverAlso = nil
	if ws := mandate.Widens(&cur, card(fewer)); len(ws) != 0 {
		t.Errorf("an address removed: %+v", ws)
	}
}

// The characters no field may hold are tafs's, code point for code point
// (testdata/buying-profile.json is tafs's vectors/buying-profile.json, copied
// byte for byte): KIFF signs nothing tafs refuses, and refuses nothing tafs
// keeps.
func TestABuyingFieldRefusesTheVectorsHiddenCharacters(t *testing.T) {
	raw, err := os.ReadFile("testdata/buying-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Hidden [][2]string }
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Hidden) == 0 {
		t.Fatalf("the vector's hidden set: %v", err)
	}
	listed := func(r rune) bool {
		for _, h := range v.Hidden {
			a, _ := strconv.ParseInt(h[0], 16, 32)
			b, _ := strconv.ParseInt(h[1], 16, 32)
			if int64(r) >= a && int64(r) <= b {
				return true
			}
		}
		return false
	}
	var differ []string
	for r := rune(0); r <= 0x10FFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		if mandate.PlainFieldForTest("Ana"+string(r)) == listed(r) {
			differ = append(differ, strconv.FormatInt(int64(r), 16))
		}
	}
	if len(differ) > 0 {
		t.Fatalf("%d code points differ from tafs's set, first %v", len(differ), differ[:min(len(differ), 10)])
	}
	// The joiners names are written with stay; a filler doesn't.
	whole := within
	whole.DeliverTo = &lyon
	whole.Buyer = &mandate.PurchaseBuyer{Name: "Mohammad\u200cReza", Email: "orders@example.com"}
	if err := mandate.ValidatePurchaseForTest("buy", buying(whole)); err != nil {
		t.Fatalf("a joiner: %v", err)
	}
	whole.Buyer.Name = "Ana\u3164Lind"
	if err := mandate.ValidatePurchaseForTest("buy", buying(whole)); err == nil {
		t.Fatal("a Hangul filler in the buyer's name was signed")
	}
}

// Every profile tafs keeps makes a Card KIFF signs, and a profile tafs refuses
// for one of the Card's own fields (the buyer, an address, the invoice, its
// VAT number) is refused here too: the vector's profiles, as a Card's purchase
// rule carries them. A field the Card may leave out (no address, no VAT
// number) and the profile's own rules (where documents go, a company's
// invoice) aren't the Card's to refuse.
func TestTheVectorsProfilesMakeCardsKIFFSigns(t *testing.T) {
	raw, err := os.ReadFile("testdata/buying-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	type address struct {
		Name, Line1, Line2, City, Region, Country string
		PostalCode                                string `json:"postal_code"`
	}
	var v struct {
		Profiles []struct {
			Name string
			Code string
			Body struct {
				Buyer *struct {
					Name, Email, Phone string
				}
				DeliverTo []address `json:"deliver_to"`
				Invoice   *struct {
					Name      string
					Address   address
					VATNumber string `json:"vat_number"`
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Profiles) == 0 {
		t.Fatalf("the vector's profiles: %v", err)
	}
	kept := func(a address) mandate.DeliveryAddress {
		return mandate.DeliveryAddress{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Region: a.Region, Country: a.Country}
	}
	cardFields := map[string]bool{"buyer_name": true, "buyer_email": true, "buyer_phone": true, "deliver_to": true, "invoice": true, "vat_number": true}
	checked := 0
	for _, p := range v.Profiles {
		b := p.Body
		r := within
		if len(b.DeliverTo) > 0 {
			first := kept(b.DeliverTo[0])
			r.DeliverTo = &first
			for _, a := range b.DeliverTo[1:] {
				r.DeliverAlso = append(r.DeliverAlso, kept(a))
			}
		}
		if b.Buyer != nil {
			r.Buyer = &mandate.PurchaseBuyer{Name: b.Buyer.Name, Email: b.Buyer.Email, Phone: b.Buyer.Phone}
		}
		if b.Invoice != nil {
			r.Invoice = &mandate.PurchaseInvoice{Name: b.Invoice.Name, Address: kept(b.Invoice.Address), VATNumber: b.Invoice.VATNumber}
		}
		missing := (p.Code == "deliver_to" && len(b.DeliverTo) == 0) || (p.Code == "vat_number" && (b.Invoice == nil || b.Invoice.VATNumber == ""))
		err := mandate.ValidatePurchaseForTest("buy", buying(r))
		switch {
		case cardFields[p.Code] && !missing:
			if err == nil {
				t.Errorf("%s: tafs refuses it (%s), and KIFF signs it", p.Name, p.Code)
			}
		default:
			if err != nil {
				t.Errorf("%s: tafs refuses it only for %q, and KIFF refuses its Card: %v", p.Name, p.Code, err)
			}
		}
		checked++
	}
	t.Logf("%d profiles checked", checked)
}

// The ways a purchase may be paid are the owner's, in their order: known ways
// only, each once. One the Card didn't allow is a change the owner signs; a
// way taken away, or the order changed among the same ways, widens nothing.
func TestTheWaysToPayAreTheOwnersOnTheCard(t *testing.T) {
	ok := within
	ok.Ways = []string{mandate.WayShopSystem, mandate.WayCardOnPage}
	if err := mandate.ValidatePurchaseForTest("buy", buying(ok)); err != nil {
		t.Fatal(err)
	}
	for name, ways := range map[string][]string{
		"a way that isn't one": {"pay_anyhow"},
		"asking as a way":      {mandate.WayShopPage, "ask"},
		"a way twice":          {mandate.WayShopPage, mandate.WayShopPage},
	} {
		bad := within
		bad.Ways = ways
		if err := mandate.ValidatePurchaseForTest("buy", buying(bad)); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	card := func(ways ...string) mandate.Mandate {
		r := within
		r.Ways = ways
		return mandate.Mandate{Grants: []mandate.Grant{buying(r)}}
	}
	cur := card(mandate.WayShopSystem, mandate.WayCardOnPage)
	if ws := mandate.Widens(&cur, card(mandate.WayCardOnPage)); len(ws) != 0 {
		t.Errorf("a way taken away: %+v", ws)
	}
	if ws := mandate.Widens(&cur, card(mandate.WayCardOnPage, mandate.WayShopSystem)); len(ws) != 0 {
		t.Errorf("the same ways reordered: %+v", ws)
	}
	if ws := mandate.Widens(&cur, card(mandate.WayShopSystem, mandate.WayCardOnPage, mandate.WayShopPage)); len(ws) != 1 || !strings.Contains(ws[0].Words, "the shop's page, opened for you to pay yourself") {
		t.Errorf("a way added: %+v", ws)
	}
	// Each way is said in the words the person chose it by, never its id.
	for way, words := range map[string]string{
		mandate.WayShopSystem:  "a payment card made just for this order, through the shop's own system",
		mandate.WayCardOnPage:  "a payment card made just for this order, on the shop's page",
		mandate.WayChromeReady: "ready in your Chrome, and you pay with your own card",
		mandate.WayShopPage:    "the shop's page, opened for you to pay yourself",
	} {
		none := card()
		ws := mandate.Widens(&none, card(way))
		if len(ws) != 1 || ws[0].Words != "Lets buy pay a new way: "+words || strings.Contains(ws[0].Words, way) {
			t.Errorf("%s added: %+v", way, ws)
		}
	}
}

// Whether the rule's purchases are made as a person or a business is the owner's, signed with the Card: one of the
// two, a business only with an invoice that names it, and a change listed as the invoice's is.
func TestAPurchaseRuleSaysWhetherItBuysAsAPersonOrABusiness(t *testing.T) {
	whole := within
	whole.DeliverTo = &lyon
	whole.Invoice = &mandate.PurchaseInvoice{Name: "Acme OÜ", Address: tallinn, VATNumber: "EE101234567"}
	for _, as := range []string{"", mandate.BuysAsPerson, mandate.BuysAsBusiness} {
		r := whole
		r.As = as
		if err := mandate.ValidatePurchaseForTest("buy", buying(r)); err != nil {
			t.Errorf("%q: %v", as, err)
		}
	}
	for name, f := range map[string]func(r *mandate.PurchaseRule){
		"neither":                       func(r *mandate.PurchaseRule) { r.As = "consumer" },
		"a business with no invoice":    func(r *mandate.PurchaseRule) { r.As, r.Invoice = mandate.BuysAsBusiness, nil },
		"a capital letter it can't say": func(r *mandate.PurchaseRule) { r.As = "Business" },
	} {
		r := whole
		f(&r)
		if err := mandate.ValidatePurchaseForTest("buy", buying(r)); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
	card := func(rule mandate.PurchaseRule) mandate.Mandate {
		m := spendMandate(500000)
		m.Grants[0].Opens = []mandate.Opening{{Class: "money"}}
		m.Grants[0].Purchase = &rule
		return m
	}
	person := whole
	person.As = mandate.BuysAsPerson
	cur := card(person)
	business := whole
	business.As = mandate.BuysAsBusiness
	listed := false
	for _, w := range mandate.Widens(&cur, card(business)) {
		listed = listed || (w.Kind == "purchase" && strings.Contains(w.Words, "invoices say"))
	}
	if !listed {
		t.Error("a person's Card made a business's isn't listed")
	}
	if ws := mandate.Widens(&cur, card(person)); len(ws) != 0 {
		t.Errorf("the same answer: %+v", ws)
	}
}

// Invariant: a purchase runs alone only inside a total its owner signed, or under a count with a figure for each
// Category: money
// Attack: a Card says it buys alone up to a figure with no total and no count, or with a figure no total or ceiling can hold
// Refused: the Card, naming what's missing; never written to ask for everything under another name
func TestARuleThatBuysAloneHasATotalOrACount(t *testing.T) {
	above := func(change func(*mandate.PurchaseRule)) error {
		r := mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, Categories: within.Categories}
		change(&r)
		return mandate.ValidatePurchaseForTest("buy", buying(r))
	}
	for name, change := range map[string]func(*mandate.PurchaseRule){
		"a week's total":    func(r *mandate.PurchaseRule) { r.PerWeek = 20000 },
		"a month's total":   func(r *mandate.PurchaseRule) { r.PerMonth = 20000 },
		"a day's total":     func(r *mandate.PurchaseRule) { r.PerDay = 3000 },
		"a count":           func(r *mandate.PurchaseRule) { r.PerDayCount = 2 },
		"a ceiling above":   func(r *mandate.PurchaseRule) { r.PerWeek, r.PerPurchase = 20000, 3500 },
		"a week in a month": func(r *mandate.PurchaseRule) { r.PerWeek, r.PerMonth = 10000, 30000 },
		"a week's total, and past it refused": func(r *mandate.PurchaseRule) {
			r.Mode, r.AloneUpTo, r.PerWeek = mandate.PurchaseWithinLimits, 0, 20000
		},
	} {
		if err := above(change); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, change := range map[string]func(*mandate.PurchaseRule){
		"no total and no count":            func(*mandate.PurchaseRule) {},
		"no figure":                        func(r *mandate.PurchaseRule) { r.AloneUpTo, r.PerWeek = 0, 20000 },
		"a figure over its total":          func(r *mandate.PurchaseRule) { r.PerWeek = 2999 },
		"a ceiling under the figure":       func(r *mandate.PurchaseRule) { r.PerWeek, r.PerPurchase = 20000, 2999 },
		"a month under its week":           func(r *mandate.PurchaseRule) { r.PerWeek, r.PerMonth = 20000, 10000 },
		"a total below zero":               func(r *mandate.PurchaseRule) { r.PerWeek, r.PerMonth = 20000, -1 },
		"a figure where every one asks":    func(r *mandate.PurchaseRule) { r.Mode, r.PerWeek = mandate.PurchaseAskEachTime, 20000 },
		"a figure where past it's refused": func(r *mandate.PurchaseRule) { r.Mode, r.PerWeek = mandate.PurchaseWithinLimits, 20000 },
	} {
		if err := above(change); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
