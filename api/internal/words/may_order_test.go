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
		with, without := w.MayOrder("€15.00"), w.MayOrder("")
		if strings.Count(with, "€15.00") != 1 || without == "" || strings.Contains(with+without, "{0}") || strings.Contains(with+without, "may_place") || with == without {
			t.Errorf("%s: %q and %q", lang, with, without)
		}
		if lang != "en" && (with == en.MayOrder("€15.00") || without == en.MayOrder("")) {
			t.Errorf("%s reads as English: %q and %q", lang, with, without)
		}
	}
}
