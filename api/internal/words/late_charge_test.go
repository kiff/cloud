package words

import (
	"strings"
	"testing"
)

// Every language's words of a charge after a purchase's end say the sum and the shop where they're to, and leave nothing unfilled.
func TestALateChargeIsWholeInEachLanguage(t *testing.T) {
	all := map[string]LateCharge{"en": lateChargeEN}
	for lang, w := range LateCharges {
		all[lang] = w
	}
	for lang, w := range all {
		for name, c := range map[string]struct {
			line         string
			amount, shop bool
		}{
			"title": {w.Title, true, true}, "line": {w.Line, true, true}, "no purchase": {w.NoPurchase, true, true}, "ask": {w.Ask, false, true},
			"ask, no shop": {w.AskNoShop, false, false}, "resume all": {w.ResumeAll, false, false},
			"paused": {w.Paused, false, false}, "paused all": {w.PausedAll, false, false}, "resume": {w.Resume, false, false}, "open": {w.Open, false, false}, "shop": {w.Shop, false, false},
		} {
			said := w.Said(c.line, "€12.00", "Test Pens")
			if c.line == "" || strings.ContainsAny(said, "{}") || strings.Contains(said, "€12.00") != c.amount || strings.Contains(said, "Test Pens") != c.shop {
				t.Errorf("%s, %s: %q", lang, name, said)
			}
		}
	}
	if _, in := LateChargeFor("pt-BR"); in != "pt" {
		t.Errorf("pt-BR reads %q", in)
	}
	if w, in := LateChargeFor("xx"); in != EN || w != lateChargeEN {
		t.Errorf("a language with none reads %q", in)
	}
}

// Where no shop's name can be read, Shop stands only where {shop} opens a line: in Ask it would sit mid-sentence ("ask A shop for
// the money back"), so the line that names no shop is said. The button for every taf isn't the one taf's, and no line gives the shop
// a grammatical gender of its own (Polish's past tense would).
func TestALateChargeWithNoShopsNameReadsRight(t *testing.T) {
	all := map[string]LateCharge{"en": lateChargeEN}
	for lang, w := range LateCharges {
		all[lang] = w
	}
	for lang, w := range all {
		for name, line := range map[string]string{"title": w.Title, "line": w.Line, "no purchase": w.NoPurchase} {
			if !strings.HasPrefix(line, "{shop}") {
				t.Errorf("%s, %s: Shop can't stand in it: %q", lang, name, line)
			}
		}
		for _, shop := range []string{"", w.Shop} {
			if said := w.AskSaid("€12.00", shop); said != w.AskNoShop || strings.Contains(said, w.Shop) {
				t.Errorf("%s, ask with no shop's name: %q", lang, said)
			}
		}
		if said := w.AskSaid("€12.00", "Test Pens"); !strings.Contains(said, "Test Pens") {
			t.Errorf("%s, ask with a shop's name: %q", lang, said)
		}
		if lang != "de" && lang != "nl" && w.ResumeAll == w.Resume {
			t.Errorf("%s: every taf's button is the one taf's: %q", lang, w.Resume)
		}
	}
	for _, line := range []string{LateCharges["pl"].Title, LateCharges["pl"].Line, LateCharges["pl"].NoPurchase} {
		if strings.Contains(line, "pobrał") {
			t.Errorf("pl gives the shop a gender: %q", line)
		}
	}
}
