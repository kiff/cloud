package words

import (
	"strings"
	"testing"
)

// Invariant: what a purchase's limit begins with says that the next purchase asks or is refused, in each language and with both its figures
// Category: truth
// Attack: under "€30 a week" of purchases it says that the next call is refused, and its person thinks that the taf stops altogether; or a language has no such line, and an empty one stands there
// Refused: each language has a line of its own, apart from a total's of calls; where there's room both say the same
func TestAPurchasesLimitSaysTheNextPurchase(t *testing.T) {
	if len(begins) < 49 {
		t.Fatalf("%d languages", len(begins))
	}
	for lang := range begins {
		w := Of(lang)
		for _, asks := range []bool{true, false} {
			bought, counted := w.AlreadyBought("€80", "€30", false, asks), w.AlreadyCounted("€80", "€30", false, asks)
			if bought == counted || !strings.Contains(bought, "€80") || !strings.Contains(bought, "€30") || strings.Contains(bought, "%s") {
				t.Errorf("%s, asks %v: %q, beside a call's %q", lang, asks, bought, counted)
			}
			if a, b := w.AlreadyBought("€10", "€30", true, asks), w.AlreadyCounted("€10", "€30", true, asks); a != b || a == "" {
				t.Errorf("%s, with room: %q and %q", lang, a, b)
			}
		}
		if w.AlreadyBought("€80", "€30", false, true) == w.AlreadyBought("€80", "€30", false, false) {
			t.Errorf("%s: asking and refusing read the same", lang)
		}
	}
}
