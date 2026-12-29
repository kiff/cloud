package words

import (
	"strings"
	"testing"
)

// shopLanguages are the eight, pt-BR and every language beyond them that KIFF speaks (EmailMore), so a language with a
// line missing is still named here.
func shopLanguages() []Lang {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	return langs
}

// Every language says, in its own words, a purchase rule's shops, one or several, and why a step that sends the delivery
// address asks, with each part filled once and never English outside English.
func TestTheShopIsSaidInEveryLanguage(t *testing.T) {
	for _, l := range shopLanguages() {
		w := Of(l)
		one, several := w.BuysOnlyAt([]string{"stationer.example"}), w.BuysOnlyAt([]string{"a.example", "b.example"})
		if strings.Count(one, "stationer.example") != 1 || !strings.Contains(several, "a.example") || !strings.Contains(several, "b.example") || one == "" {
			t.Errorf("%s: %q / %q", l, one, several)
		}
		if w.BuysOnlyAt(nil) != "" {
			t.Errorf("%s: a line for no shop", l)
		}
		named, none := w.HeldAddressGoes("other.example", true), w.HeldAddressGoes("other.example", false)
		for _, line := range []string{named, none} {
			if strings.Count(line, "other.example") != 1 || strings.Contains(line, "%!") || strings.HasSuffix(line, ".") {
				t.Errorf("%s: %q", l, line)
			}
		}
		if named == none {
			t.Errorf("%s: a Card that names shops reads as one that names none: %q", l, named)
		}
		if l != EN && (named == en.HeldAddressGoes("other.example", true) || one == en.BuysOnlyAt([]string{"stationer.example"})) {
			t.Errorf("%s: reads English", l)
		}
	}
}
