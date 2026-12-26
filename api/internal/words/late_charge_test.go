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
