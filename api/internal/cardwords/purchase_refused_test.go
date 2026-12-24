package cardwords

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A purchase over one of a rule's four figures is refused without asking,
// in either mode (OverCard runs before the mode is read), so a line with a
// figure says so, right after its last figure and before the shops; a rule
// with no figure says nothing of it. In every language.
func TestAPurchaseLineSaysAPurchaseOverALimitIsRefused(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL, "pt-BR"}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	shops := []string{"book_stores"}
	for _, l := range langs {
		w := words.Of(l)
		if w.PurchaseOverRefused == "" {
			t.Fatalf("%s: no PurchaseOverRefused", l)
		}
		for _, mode := range []string{mandate.PurchaseAskEachTime, mandate.PurchaseWithinLimits} {
			for _, p := range []Purchase{
				{Mode: mode, Currency: "EUR", PerPurchase: 500, Categories: shops},
				{Mode: mode, Currency: "EUR", PerDay: 1500, Categories: shops},
				{Mode: mode, Currency: "EUR", PerDayCount: 3, Categories: shops},
				{Mode: mode, Currency: "EUR", PerPurchase: 500, PerDay: 1500, PerDayCount: 3, PerHour: 2, Categories: shops},
			} {
				line, err := PurchaseLine(p, w)
				if err != nil {
					t.Fatalf("%s %s: %v", l, mode, err)
				}
				half, shop := strings.Index(line, w.PurchaseOverRefused), strings.Index(line, w.AtShops(w.ShopKinds["book_stores"]))
				if half < 0 || shop < 0 || half > shop || strings.Count(line, w.PurchaseOverRefused) != 1 {
					t.Errorf("%s %s %+v: %q lacks the refused half before the shops", l, mode, p, line)
				}
			}
			line, err := PurchaseLine(Purchase{Mode: mode, Currency: "EUR", Categories: shops}, w)
			if err != nil || strings.Contains(line, w.PurchaseOverRefused) {
				t.Errorf("%s %s: a rule with no figure says a purchase over a limit is refused: %q %v", l, mode, line, err)
			}
		}
	}
	got, _ := PurchaseLine(Purchase{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 500, PerDay: 1500, Categories: shops}, words.Of(words.EN))
	if want := "Buys within these limits without asking you · up to €5 a purchase · up to €15 a day · a purchase over a limit is refused · the first time at a shop where you haven't approved a purchase before, asks you · past KIFF's own safety stop for the day, asks you · only these kinds of shop: bookshops"; got != want {
		t.Errorf("en:\n%q\nwant\n%q", got, want)
	}
}

// Invariant: a Card that buys alone up to a figure says the figure, each total it's inside, and what happens past them, in
// every language KIFF writes a Card in
// Category: money, truth
// Attack: a week's or a month's total is on the Card and not on the line; or the line says that past a limit it's refused,
// where it asks
// Refused: each figure is on the line, in its own words, and past them it asks; only over a ceiling they set is it refused
func TestALineThatBuysAloneSaysEachOfItsFigures(t *testing.T) {
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	shops := []string{"book_stores"}
	for _, l := range langs {
		w := words.Of(l)
		said := func(v int64) string { return Money(v, "EUR", 2, w) }
		line, err := PurchaseLine(Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 9000, PerMonth: 20000, PerPurchase: 3500, Categories: shops}, w)
		if err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		at := -1
		for _, part := range []string{w.BuysAloneUpTo(said(3000)), w.PerWeekBuys(said(9000)), w.PerMonthBuys(said(20000)), w.PurchasePastAsks, w.PurchaseOverRefusedAt(said(3500)), w.PurchaseNewShop, w.PurchaseOwnStop, w.AtShops(w.ShopKinds["book_stores"])} {
			i := strings.Index(line, part)
			if part == "" || i <= at {
				t.Errorf("%s: %q isn't on the line in its place: %q", l, part, line)
			}
			at = i
		}
		if strings.Contains(line, w.PurchaseOverRefused) {
			t.Errorf("%s: says that past a limit it's refused, where it asks: %q", l, line)
		}
		month, err := PurchaseLine(Purchase{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerMonth: 20000, Categories: shops}, w)
		if err != nil || !strings.Contains(month, w.PerMonthBuys(said(20000))) || !strings.Contains(month, w.PurchaseOverRefused) || strings.Contains(month, w.PurchaseNewShop) || strings.Contains(month, w.PurchaseOwnStop) {
			t.Errorf("%s: a month's total where every purchase asks: %q %v", l, month, err)
		}
	}
	for name, p := range map[string]Purchase{
		"no figure":                     {Mode: mandate.PurchaseAsksAbove, Currency: "EUR", PerWeek: 9000, Categories: shops},
		"a figure where every one asks": {Mode: mandate.PurchaseAskEachTime, Currency: "EUR", AloneUpTo: 3000, Categories: shops},
	} {
		if line, err := PurchaseLine(p, words.Of(words.EN)); err == nil {
			t.Errorf("%s: drawn as %q", name, line)
		}
	}
	got, _ := PurchaseLine(Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerMonth: 20000, Categories: shops}, words.Of(words.EN))
	if want := "Buys up to €30 a purchase without asking you · up to €200 in any 30 days · past any of these limits, asks you each time · the first time at a shop where you haven't approved a purchase before, asks you · past KIFF's own safety stop for the day, asks you · only these kinds of shop: bookshops"; got != want {
		t.Errorf("en:\n%q\nwant\n%q", got, want)
	}
}
