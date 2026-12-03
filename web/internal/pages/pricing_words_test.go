package pages

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The words hold no figure: every price, credit count and day count comes from
// the constants, so a price changes in one place for every language.
func TestPricingWordsHoldNoFigures(t *testing.T) {
	digit := regexp.MustCompile(`[0-9]`)
	for lang, w := range map[string]pricingWords{"en": pricingEN, "de": pricingDE, "fr": pricingFR, "es": pricingES, "it": pricingIT, "nl": pricingNL, "pl": pricingPL, "pt": pricingPT} {
		var all []string
		all = append(all, w.Title, w.Sub, w.TabIndividual, w.TabCompany, w.AMonthVAT, w.BuyWeb, w.OrApp, w.IncludedTitle,
			w.PacksTitle, w.PacksSub, w.CompanyName, w.CompanySeat, w.LargerName, w.Larger, w.CompareTitle,
			w.ComparePerThousandCompanyVAT, w.FAQTitle, w.Small, w.Details, w.CreditsAMonth("N"), w.PackLine("N"), w.PerThousand("N"),
			w.CompanyPool("N", "P"), w.Meta("A", "B", "C", "D", "E", "F", "G"))
		all = append(all, w.CompareHead[:]...)
		all = append(all, w.Included("N", "J")...)
		for _, qa := range w.FAQ("D") {
			all = append(all, qa[0], qa[1])
		}
		for _, line := range w.TierFor {
			all = append(all, line)
		}
		for _, s := range all {
			// "1,000" ("1.000" in German) names the unit the page prices
			// per, not a price.
			if digit.MatchString(strings.ReplaceAll(s, w.Cost.number(1000), "")) {
				t.Errorf("%s: a figure in the words: %q", lang, s)
			}
		}
		for _, tier := range pricingTiers() {
			if w.TierFor[tier.Plan] == "" {
				t.Errorf("%s: no line for %s", lang, tier.Plan)
			}
		}
	}
}

// Each tier's bar width has its class in the stylesheet, so the bars are drawn
// to scale with no inline style.
func TestPricingBarsHaveTheirClasses(t *testing.T) {
	css, err := os.ReadFile("../assets/static/css/home.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range pricingTiers() {
		class := ".k-bar-" + itoa(barPercent(tier.Credits)) + " "
		if !strings.Contains(string(css), class) {
			t.Errorf("%s's bar has no %q in home.css", tier.Name, class)
		}
	}
	if perThousand(1149, 500) != 2298 || perThousand(2999, 1500) != 1999 || perThousand(8499, 5000) != 1700 {
		t.Error("per 1,000 isn't rounded to the nearest cent")
	}
}
