package cardwords

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a purchase's terms are its line, word for word and in order, and only how it buys may stand under Details
// Category: truth of what's signed
// Attack: an app cuts the line at a dot that an address holds; a figure, the total, a count, where it's delivered, how it's paid, the
// shops, or what asks first stands folded, and its person says yes without having seen it
// Refused: each term is KIFF's own, the line is their join, and none of those is ever folded, in any language
func TestAPurchasesTermsAreItsLineAndNoneOfItsMoneyFolds(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	address := "Test Buyer · 2nd floor, 1 Rue de Test, 75001 Paris, FR"
	for _, l := range langs {
		w := words.Of(l)
		said := func(v int64) string { return Money(v, "EUR", 2, w) }
		for name, p := range map[string]Purchase{
			"alone up to a figure": {Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerPurchase: 9000, PerDay: 4000, PerWeek: 10000, PerMonth: 20000, PerDayCount: 3, PerHour: 2,
				FillsIn: true, Ways: []string{mandate.WayCardOnPage}, Categories: []string{"book_stores"}, DeliverTo: address, Shops: []string{"stationer.example", "paper.example"}, Buyer: "Test Buyer", Invoice: "Test Ltd"},
			"within its limits": {Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 3000, PerWeek: 10000, Categories: []string{"book_stores"}, DeliverTo: address},
			"asks each time":    {Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerWeek: 10000, Categories: []string{"book_stores"}, DeliverTo: address},
		} {
			terms, err := PurchaseTerms(p, w)
			line, err2 := PurchaseLine(p, w)
			if err != nil || err2 != nil || joined(terms) != line {
				t.Fatalf("%s, %s: %v %v", l, name, err, err2)
			}
			kinds := map[string]string{} // by its words
			for _, one := range terms {
				if one.Kind == "" || strings.TrimSpace(one.Words) == "" {
					t.Errorf("%s, %s: %+v", l, name, one)
				}
				if one.Folded && one.Kind != TermFillsIn {
					t.Errorf("%s, %s: %q is folded, and it's %s", l, name, one.Words, one.Kind)
				}
				kinds[one.Words] = one.Kind
			}
			want := map[string]string{w.PerWeekBuys(said(10000)): TermLimit, w.AtShops(w.ShopKinds["book_stores"]): TermShops, w.DeliversOnlyTo(address): TermDelivers}
			if at := w.BuysOnlyAt(p.Shops); at != "" {
				want[at] = TermAsks
			} else if len(p.Shops) > 0 {
				t.Errorf("%s, %s: its shops aren't said", l, name)
			}
			switch p.Mode {
			case mandate.PurchaseAsksAbove:
				want[w.BuysAloneUpTo(said(3000))], want[w.PurchasePastAsks], want[w.PurchaseOverRefusedAt(said(9000))] = TermBuys, TermAsks, TermRefused
				want[w.PurchaseNewShop], want[w.PurchaseOwnStop], want[w.PaysOnly("1. "+w.PayWays[mandate.WayCardOnPage])] = TermAsks, TermAsks, TermWays
				fills, asks := w.FillsInApart()
				if (fills == "") != (asks == "") {
					t.Errorf("%s: one half of what it does on the shop's pages: %q, %q", l, fills, asks)
				}
				if asks != "" {
					want[fills], want[asks] = TermFillsIn, TermAsks
				} else {
					want[w.FillsInToBuy] = TermFillsIn
				}
				for _, one := range terms {
					if one.Folded && one.Words != fills {
						t.Errorf("%s: %q is folded, and it says what asks too", l, one.Words)
					}
				}
			case mandate.PurchaseWithinLimits:
				want[w.BuysWithin], want[w.PurchaseOverRefused], want[w.PurchaseNewShop] = TermBuys, TermRefused, TermAsks
			default:
				want[w.BuysAsks], want[w.PurchaseOverRefused] = TermBuys, TermRefused
			}
			for says, kind := range want {
				if kinds[says] != kind {
					t.Errorf("%s, %s: %q is %q, want %q", l, name, says, kinds[says], kind)
				}
			}
		}
	}
}

// Several kinds of shop are joined as each language joins a list.
func TestSeveralKindsOfShopAreJoinedAsTheirLanguageJoinsAList(t *testing.T) {
	for _, l := range []words.Lang{words.EN, "ja", "ar", "th", "de"} {
		w := words.Of(l)
		want := w.AtShops(w.ShopKinds["book_stores"] + w.ListSep + w.ShopKinds["florists"])
		if got, err := ShopKinds([]string{"book_stores", "florists"}, w); err != nil || got != want {
			t.Errorf("%s: %q, want %q (%v)", l, got, want, err)
		}
	}
	if ja := words.Of("ja"); ja.ListSep == ", " {
		t.Error("the test's own case is gone")
	}
}

// Invariant: a purchase's limit that's used up says so of the next purchase, for each figure and each count, and what its rule makes of it
// Category: truth, money
// Attack: "€30 a week" with €30 bought says that the next call is refused, or says nothing
// Refused: each says the next purchase, asked where the rule asks past it and refused where it refuses; one with room says its figures alone
func TestWhatWasBoughtIsSaidOfTheNextPurchase(t *testing.T) {
	w := words.Of(words.EN)
	p := Purchase{Currency: "EUR", PerPurchase: 9000, PerDay: 1000, PerWeek: 2000, PerMonth: 3000, PerDayCount: 4, PerHour: 5, Categories: []string{"book_stores"}, DeliverTo: "Test Buyer, 75001 Paris, FR"}
	for mode, end := range map[string]string{mandate.PurchaseAsksAbove: "so you're asked before the next purchase", mandate.PurchaseWithinLimits: "so the next purchase is refused"} {
		if p.Mode = mode; mode == mandate.PurchaseAsksAbove {
			p.AloneUpTo = 500
		} else {
			p.AloneUpTo = 0
		}
		p.Bought = &Bought{Day: 1000, Week: 2500, Month: 3000, InDay: 4, InHour: 5}
		line, err := PurchaseLine(p, w)
		if err != nil {
			t.Fatal(err)
		}
		for _, figures := range []string{"€10 of €10", "€25 of €20", "€30 of €30", "4 of 4", "5 of 5"} {
			if !strings.Contains(line, "Already counted: "+figures+", "+end) {
				t.Errorf("%s: no %s, %s: %q", mode, figures, end, line)
			}
		}
		p.Bought = &Bought{Day: 999, Week: 1999, Month: 2999, InDay: 3, InHour: 4}
		if line, _ = PurchaseLine(p, w); strings.Count(line, "Already counted: ") != 5 || strings.Contains(line, "next") {
			t.Errorf("%s, with room: %q", mode, line)
		}
	}
}
