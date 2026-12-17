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
	if want := "Buys within these limits without asking you · up to €5 a purchase · up to €15 a day · a purchase over a limit is refused · only these kinds of shop: bookshops"; got != want {
		t.Errorf("en:\n%q\nwant\n%q", got, want)
	}
}
