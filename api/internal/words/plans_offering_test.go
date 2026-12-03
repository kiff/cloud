package words

import (
	"strings"
	"testing"
)

// Every app language has the offering's lines of its own, whole: each key,
// {n} only where English has it, and a language with a line missing reads
// English, never half of each.
func TestOfferingWordsInEveryAppLanguage(t *testing.T) {
	en := OfferingWordsFor("en")
	if en.Tag != "en" || en.Count(OfferIncCredits, 3000) != "3,000 credits a month for your tafs' runs" || en.Count(OfferPackLine, 1500) != "1,500 credits" {
		t.Fatalf("English: %q %q", en.Count(OfferIncCredits, 3000), en.Count(OfferPackLine, 1500))
	}
	if len(offeringLines) != 43 {
		t.Fatalf("%d app languages beyond English, want 43", len(offeringLines))
	}
	for tag, lines := range offeringLines {
		if len(lines) != len(offeringKeys) {
			t.Errorf("%s: %d lines, want %d", tag, len(lines), len(offeringKeys))
		}
		header := map[string]string{"zh": "zh-Hant", "sr": "sr-Latn"}[tag]
		if header == "" {
			header = tag
		}
		o := OfferingWordsFor(header)
		if o.Tag != tag {
			t.Errorf("%s reads %s", header, o.Tag)
			continue
		}
		for _, k := range offeringKeys {
			s := o.Count(k, 12000)
			if s == "" || strings.ContainsAny(s, "{}") || strings.Contains(offeringEN[k], "{n}") != strings.Contains(o.Line(k), "{n}") {
				t.Errorf("%s: %s is %q", tag, k, s)
			}
			if s == en.Count(k, 12000) && !(tag == "nl" && k == OfferPackLine) {
				t.Errorf("%s: %s reads English", tag, k)
			}
		}
	}
	if got := OfferingWordsFor("fr-FR").Count(OfferPackLine, 1500); got != "1 500 crédits" && got != "1 500 crédits" {
		t.Errorf("fr: %q", got)
	}
	if o := OfferingWordsFor("zz, lv;q=0.5"); o.Tag != "lv" || o.Line(OfferBadgeNew) != "Jauns" {
		t.Errorf("lv: %s %q", o.Tag, o.Line(OfferBadgeNew))
	}
	// A language with an offering line missing reads English whole.
	saved := offeringLines["lv"][OfferNone]
	delete(offeringLines["lv"], OfferNone)
	defer func() { offeringLines["lv"][OfferNone] = saved }()
	if o := OfferingWordsFor("lv"); o.Tag != "en" || o.Plan.Line(500) != "500 credits a month" {
		t.Errorf("lv with a line missing: %s %q", o.Tag, o.Plan.Line(500))
	}
}
