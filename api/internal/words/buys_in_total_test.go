package words

import (
	"strings"
	"testing"
)

// Invariant: a Card that buys inside a total says so in each language that says how a purchase is made, with the amount once
// Category: truth of what's signed
// Attack: a language with no words for a time, or one that drops the amount
func TestBuyingInsideATotalIsSaidInEveryLanguage(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL}
	for tag := range EmailMore {
		if EmailGroupComplete(Lang(tag), "cardlines") {
			langs = append(langs, Lang(tag))
		}
	}
	if len(langs) < 45 {
		t.Fatalf("only %d languages", len(langs))
	}
	for _, l := range langs {
		w, seen := Of(l), map[string]string{}
		for _, window := range []string{"calendar_day", "rolling_7d", "rolling_30d"} {
			said := w.BuysInTotal(window, "€200")
			if strings.Count(said, "€200") != 1 || strings.Contains(said, "{0}") || strings.HasSuffix(said, ".") || seen[said] != "" {
				t.Errorf("%s, %s: %q", l, window, said)
			}
			seen[said] = window
		}
		if w.BuysInTotal("rolling_1h", "€200") != "" {
			t.Errorf("%s has words for a time that no purchase is counted over", l)
		}
	}
	if got := Of(EN).BuysInTotal("rolling_7d", "€200"); got != "Buys by itself up to €200 in any 7 days, with no limit for each purchase" {
		t.Errorf("%q", got)
	}
}
