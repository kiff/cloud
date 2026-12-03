package pages

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/kiff/cloud/web/internal/components"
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

// Every language the page is served in is one of the site's, and under every
// Buy (each Solo tier, each pack, Company) the page links Japan's seller
// notice, in the page's words or the English line.
func TestPricingLanguagesLinkJapansNotice(t *testing.T) {
	langs := PricingLanguages()
	if len(langs) != 7 {
		t.Fatalf("languages: %v", langs)
	}
	buys := len(pricingTiers()) + len(pricingPacks()) + 1
	check := func(lang string, page templ.Component, w pricingWords) {
		var b strings.Builder
		if err := page.Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		html := b.String()
		if n := strings.Count(html, `href="`+JapanNoticePath+`"`); n != buys {
			t.Errorf("%s: %d links to Japan's notice, want one under each of the %d Buys", lang, n, buys)
		}
		if w.japanNotice() == "" || !strings.Contains(html, templ.EscapeString(w.japanNotice())) {
			t.Errorf("%s: the notice's line %q isn't on the page", lang, w.japanNotice())
		}
	}
	check("en", Pricing(PricingView{}), pricingEN)
	for _, lang := range langs {
		if !components.IsSiteLanguage(lang) {
			t.Errorf("%s isn't a site language", lang)
		}
		page, ok := PricingInLang(lang, PricingView{})
		if !ok {
			t.Fatalf("%s: no page", lang)
		}
		check(lang, page, pricingLangs[lang])
	}
	if _, ok := PricingInLang("en", PricingView{}); ok {
		t.Error("English is served at /pricing, not /en/pricing")
	}
	if pricingDE.JapanNotice == "" || pricingEN.JapanNotice == "" {
		t.Error("English and German have their own notice lines")
	}
}
