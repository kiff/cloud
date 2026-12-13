package pages

import (
	"strings"
	"testing"
)

// The questions' plans answer takes every price from the price table, in each
// language's money with a no-break space, and no placeholder is ever left on
// the page.
func TestTheQuestionsPricesComeFromThePriceTable(t *testing.T) {
	for lang := range tafsAsks {
		a := tafsAskIn(lang)
		c := tafsCostWords{Lang: lang}
		for i, qa := range a.QA {
			if strings.ContainsAny(qa[0]+qa[1], "{}") {
				t.Errorf("%s: question %d still has a placeholder: %q", lang, i+1, qa[1])
			}
		}
		plans := a.QA[4][1]
		for name, cents := range map[string]int{"Solo": TafsSoloCents, "Solo Plus": TafsSoloPlusCents, "Solo Max": TafsSoloMaxCents, "Company's seat": CompanySeatCents} {
			want := strings.ReplaceAll(c.money(cents), " ", " ")
			if !strings.Contains(plans, want) {
				t.Errorf("%s: the plans answer doesn't carry %s's price %q: %q", lang, name, want, plans)
			}
		}
	}
}
