package pages

import (
	"bytes"
	"context"
	"html"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/components"
)

// renderTafsPricing renders /tafs/pricing in lang as its route does.
func renderTafsPricing(t *testing.T, lang string, o OfferLinks) string {
	t.Helper()
	page, ok := Translation(lang, "/tafs/pricing")
	if !ok {
		t.Fatalf("/tafs/pricing isn't served in %s", lang)
	}
	ctx := components.WithCanonicalPath(context.Background(), components.LangPath(lang, "/tafs/pricing"))
	ctx = components.WithHTMLLanguage(ctx, lang)
	var b bytes.Buffer
	if err := page(o).Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// /tafs/pricing is served in the eight site languages, each with every one of
// its own lines, the lines it shares with /upgrade and /tafs/download, and no
// placeholder left unfilled.
func TestTafsPricingSpeaksEveryLanguage(t *testing.T) {
	if len(tafsPricingByLang) != len(components.SiteLanguages) {
		t.Fatalf("/tafs/pricing has %d languages, want the %d site languages", len(tafsPricingByLang), len(components.SiteLanguages))
	}
	for _, lang := range components.SiteLanguages {
		t.Run(lang, func(t *testing.T) {
			page := renderTafsPricing(t, lang, OfferLinks{})
			v := tafsPricingViewIn(lang, OfferLinks{})
			var want []string
			rv := reflect.ValueOf(v.W)
			for i := 0; i < rv.NumField(); i++ {
				f := rv.Type().Field(i)
				if f.Type.Kind() != reflect.String || f.Name == "Lang" {
					continue
				}
				if strings.TrimSpace(rv.Field(i).String()) == "" {
					t.Errorf("%s is empty", f.Name)
				}
				if !strings.HasSuffix(f.Name, "F") {
					want = append(want, rv.Field(i).String())
				}
			}
			for _, plan := range []string{"solo", "solo_plus", "solo_max"} {
				want = append(want, v.W.Who[plan])
				want = append(want, v.gets(plan)...)
			}
			for _, tier := range pricingTiers() {
				want = append(want, v.creditsN(tier.Credits), v.tierPerThousand(tier), v.U.Choose(tier.Name))
			}
			for _, p := range pricingPacks() {
				want = append(want, v.creditsN(p.Credits), v.packPerThousand(p))
			}
			for _, b := range pickerBands() {
				want = append(want, v.pickWeek(b), v.pickPlan(b))
			}
			want = append(want, v.pickNote())
			want = append(want, v.includes()...)
			want = append(want, v.limits()...)
			want = append(want, v.aUse(), v.aCancel())
			want = append(want, v.aOut(), v.jobBody(), v.freeBody(), v.U.CompanyTitle, v.companyLine(), v.U.CompanySetup,
				v.U.TalkToUs, v.U.Terms, v.U.JapanNotice, v.U.PricingDetails, v.Get)
			for _, s := range want {
				if !strings.Contains(page, html.EscapeString(s)) {
					t.Errorf("missing %q", s)
				}
			}
			text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(mainOf(page), " ")
			if strings.ContainsAny(text, "{}") {
				t.Errorf("a placeholder is left unfilled")
			}
			if !strings.Contains(page, `<html lang="`+components.LangTag(lang)+`"`) {
				t.Errorf("the page isn't marked as %s", lang)
			}
		})
	}
}

// Each Choose opens /upgrade, on the app host's own path, on KIFF's id for the
// item and in the page's language; nothing else on the page goes there.
func TestTafsPricingChoosesOnUpgrade(t *testing.T) {
	for _, lang := range components.SiteLanguages {
		page := renderTafsPricing(t, lang, OfferLinks{})
		var want []string
		for _, q := range []string{"plan=solo", "plan=solo_max", "plan=solo_plus", "pack=credits-500", "pack=credits-1000", "pack=credits-1500", "pack=credits-3000", "pack=credits-12000"} {
			want = append(want, `href="/upgrade?lang=`+lang+`&amp;`+q+`"`)
		}
		got := regexp.MustCompile(`href="/upgrade[^"]*"`).FindAllString(page, -1)
		if strings.Join(sorted(got), " ") != strings.Join(sorted(want), " ") {
			t.Errorf("%s: /upgrade links %v, want %v", lang, got, want)
		}
		if !strings.Contains(page, `href="`+CompanyCheckoutPath+`"`) || !strings.Contains(page, `href="`+html.EscapeString(CompanyMail)+`"`) {
			t.Errorf("%s: no Set up Company or Talk to us", lang)
		}
	}
	// A booking link, when configured, is Talk to us.
	if page := renderTafsPricing(t, "de", OfferLinks{TalkURL: "https://cal.example/kiff"}); !strings.Contains(page, `href="https://cal.example/kiff"`) || strings.Contains(page, html.EscapeString(CompanyMail)) {
		t.Error("the configured booking link isn't Talk to us")
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// The page's figures are the site's constants, the ones KIFF's checkout sells
// at, and in English they read as kiff.dev/pricing showed them before it moved
// here.
func TestTafsPricingFiguresAreTheConstants(t *testing.T) {
	page := html.UnescapeString(renderTafsPricing(t, "en", OfferLinks{}))
	// Each price is its rate per 1,000 credits times its size, never a .99.
	for _, s := range []string{
		"€12.45", "€48.90", "€148.80", "€11.70", "€21.80", "€29.84", "€51", "€204",
		"€24.90 per 1,000 credits", "€16.30 per 1,000 credits", "€12.40 per 1,000 credits",
		"€23.40 per 1,000", "€21.80 per 1,000", "€19.89 per 1,000", "€17.00 per 1,000",
		"500 credits", "1,000 credits", "1,500 credits", "3,000 credits", "12,000 credits",
		"a seat a month, plus VAT. 500 credits a seat, pooled, then €0.01 a credit",
		"about 4 new jobs a month",
		// tafs' limits, from their constants.
		"as often as every 15 minutes", "up to 15 minutes at a stretch",
		"up to 5 a message, images up to 10 MB, PDFs 25 MB, text, CSV, Markdown, Word and Excel files 2 MB",
		"up to 10 MB each", "kept for 30 days", "wait up to 48 hours", "after 48 hours",
		"a median of 4 to 22 credits, and 9 runs in 10 use fewer than 60",
	} {
		if !strings.Contains(page, s) {
			t.Errorf("missing %q", s)
		}
	}
	// Company's line opens on its seat's price, as the old page's did.
	if line := (tafsPricingViewIn("en", OfferLinks{})).companyLine(); !strings.HasPrefix(line, "€10.50 ") {
		t.Errorf("Company's line is %q", line)
	}
	// And they are the constants'.
	en := tafsCostWords{Lang: "en"}
	prices := []int{TafsSoloCents, TafsSoloPlusCents, TafsSoloMaxCents, CompanySeatCents}
	for _, p := range pricingPacks() {
		if p.Cents <= 0 {
			t.Errorf("the %d pack has no price", p.Credits)
		}
		prices = append(prices, p.Cents)
	}
	for _, c := range prices {
		p := en.money(c)
		if c%100 == 0 {
			p = strings.TrimSuffix(p, ".00")
		}
		if !strings.Contains(page, p) {
			t.Errorf("no price %s", p)
		}
	}
	if len(pricingPacks()) != len(TafsPackCents) {
		t.Errorf("the page lists %d packs, the site sells %d", len(pricingPacks()), len(TafsPackCents))
	}
}

// The footer keeps the Terms, Japan's seller notice (which its law asks a buyer
// to be able to read before paying), the pricing details and the way to get
// tafs, each in the page's language where it has one; no link goes to the old
// /pricing.
func TestTafsPricingFooterAndLinks(t *testing.T) {
	for _, lang := range components.SiteLanguages {
		page := renderTafsPricing(t, lang, OfferLinks{})
		for _, href := range []string{components.LangPath(lang, "/terms"), JapanNoticePath, pricingDetailsPath, components.LangPath(lang, "/tafs/download")} {
			if !strings.Contains(page, `href="`+href+`"`) {
				t.Errorf("%s: no link to %s", lang, href)
			}
		}
		if regexp.MustCompile(`href="(/[a-z]{2})?/pricing[#"?]`).MatchString(page) {
			t.Errorf("%s: a link goes to the old /pricing", lang)
		}
	}
}

// Every tier's credits bar has its width drawn (home.css).
func TestPricingBarsAreDrawn(t *testing.T) {
	css, err := os.ReadFile("../assets/static/css/home.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range pricingTiers() {
		class := ".k-bar-" + itoa(barPercent(tier.Credits)) + " {"
		if !strings.Contains(string(css), class) {
			t.Errorf("%s's bar: home.css has no %s", tier.Name, class)
		}
	}
}

// The plan picker's bands come from the tiers' credits and the measured job,
// at JobMedianHighCredits a job and 52 weeks to 12 months: up to 5 a week is
// Solo, 6 to 31 Solo Plus, 32 to 125 Solo Max, and past that Solo Max again,
// with packs. They follow the constants and never leave a gap.
func TestThePickersBandsAreTheTiersAtAMeasuredJob(t *testing.T) {
	bands := pickerBands()
	tiers := pricingTiers()
	if len(bands) != len(tiers)+1 {
		t.Fatalf("%d bands for %d tiers, want one each and one past the largest", len(bands), len(tiers))
	}
	if bands[0].From != 0 {
		t.Fatalf("the first band starts at %d, not 0", bands[0].From)
	}
	for i, b := range bands[:len(tiers)] {
		if b.Plan != tiers[i].Plan {
			t.Fatalf("band %d fits %s, not %s", i, b.Plan, tiers[i].Plan)
		}
		if want := tiers[i].Credits * 12 / (52 * JobMedianHighCredits); b.To != want {
			t.Fatalf("%s's band ends at %d a week, want %d", b.Plan, b.To, want)
		}
		if b.To < b.From {
			t.Fatalf("%s's band runs %d to %d", b.Plan, b.From, b.To)
		}
		// A tier's top fits in its credits; one job more doesn't.
		if b.To*52*JobMedianHighCredits > tiers[i].Credits*12 || (b.To+1)*52*JobMedianHighCredits <= tiers[i].Credits*12 {
			t.Fatalf("%s's band ends at %d, not the most its %d credits cover", b.Plan, b.To, tiers[i].Credits)
		}
		if next := bands[i+1]; next.From != b.To+1 {
			t.Fatalf("a gap or an overlap after %s: %d, then %d", b.Plan, b.To, next.From)
		}
	}
	last := bands[len(bands)-1]
	if last.To != 0 || last.Plan != tiers[len(tiers)-1].Plan {
		t.Fatalf("the last band is %+v, want open-ended on the largest tier", last)
	}
	// Today's figures, so a change to the tiers or the measure is seen here.
	got := [][3]any{}
	for _, b := range bands {
		got = append(got, [3]any{b.From, b.To, b.Plan})
	}
	want := [][3]any{{0, 5, "solo"}, {6, 31, "solo_plus"}, {32, 125, "solo_max"}, {126, 0, "solo_max"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bands %v, want %v", got, want)
	}
}

// The picker's lines read as English states them: each band's choice and its
// tier, and the measured job in the note, from the constants.
func TestThePickersLinesNameTheirTier(t *testing.T) {
	v := tafsPricingViewIn("en", OfferLinks{})
	var got []string
	for _, b := range pickerBands() {
		got = append(got, v.pickWeek(b)+" | "+v.pickPlan(b))
	}
	want := []string{
		"Up to 5 a week | Solo, " + v.price(TafsSoloCents) + " a month",
		"6 to 31 a week | Solo Plus, " + v.price(TafsSoloPlusCents) + " a month",
		"32 to 125 a week | Solo Max, " + v.price(TafsSoloMaxCents) + " a month",
		"More than 125 a week | Solo Max, adding a pack if a month runs over. If several people work with tafs: the company plan below.",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the picker reads\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if n := v.pickNote(); !strings.HasPrefix(n, "Worked out at 22 credits each") {
		t.Errorf("the note reads %q", n)
	}
}
