package words

import (
	"strings"
	"testing"
)

// Invariant: a step whose press may place an order says so in each language, with the page's total or that it shows none
// Category: what a yes is given to
// Attack: a language has no such sentence, so its reader is shown an empty line, English, or the step's raw word
// Refused: each language KIFF writes has both, each its own, and the total stands in the first alone, once
func TestAPressThatMayPlaceAnOrderSaysSoInEachLanguage(t *testing.T) {
	if len(mayOrder) != len(saidOf) {
		t.Fatalf("%d languages, want %d", len(mayOrder), len(saidOf))
	}
	en := Of("en")
	for lang := range saidOf {
		w := Of(lang)
		if bare := w.MayOrderBare("15.00"); strings.Count(bare, "15.00") != 1 || strings.Contains(bare, "{0}") || bare == w.MayOrder("15.00") || lang != "en" && bare == en.MayOrderBare("15.00") {
			t.Errorf("%s: a total with no currency: %q", lang, bare)
		}
		with, without, saved := w.MayOrder("€15.00"), w.MayOrder(""), w.SavedWayToPay()
		if saved == "" || strings.Contains(saved, "{0}") || saved == with || saved == without || lang != "en" && saved == en.SavedWayToPay() {
			t.Errorf("%s: a saved way to pay: %q", lang, saved)
		}
		if strings.Count(with, "€15.00") != 1 || without == "" || strings.Contains(with+without, "{0}") || strings.Contains(with+without, "may_place") || with == without {
			t.Errorf("%s: %q and %q", lang, with, without)
		}
		if lang != "en" && (with == en.MayOrder("€15.00") || without == en.MayOrder("")) {
			t.Errorf("%s reads as English: %q and %q", lang, with, without)
		}
	}
}
