package words

import (
	"strings"
	"testing"
	"unicode"
)

// The category lines' words: every language KIFF writes Cards in has each of
// them as its own, none carries a figure (amounts are cardwords' own lines),
// and the door label holds the door's name as given.
var categoryLineKeys = []string{"GroupGoesAhead", "GroupAsksFirst", "GroupHandsToYou", "GroupCant",
	"CatRead", "CatSearch", "CatChange", "CatSend", "CatIdentity", "CatDataOut", "CatMoney", "CatClosed",
	"LineUnclearAsks", "LineUnclearCant"}

func categoryWords(c Cards) []string {
	return []string{c.GroupGoesAhead, c.GroupAsksFirst, c.GroupHandsToYou, c.GroupCant,
		c.CatRead, c.CatSearch, c.CatChange, c.CatSend, c.CatIdentity, c.CatDataOut, c.CatMoney, c.CatClosed,
		c.LineUnclearAsks, c.LineUnclearCant, c.Replying("{door}")}
}

func TestEveryLanguageHasTheCategoryLines(t *testing.T) {
	check := func(lang string, w []string) {
		for i, v := range w {
			name := "Replying"
			if i < len(categoryLineKeys) {
				name = categoryLineKeys[i]
			}
			if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v {
				t.Errorf("%s: %s is %q", lang, name, v)
			}
			if strings.IndexFunc(v, unicode.IsDigit) >= 0 {
				t.Errorf("%s: %s carries a figure: %q", lang, name, v)
			}
		}
		if !strings.Contains(w[len(w)-1], "{door}") {
			t.Errorf("%s: the door label drops the door: %q", lang, w[len(w)-1])
		}
	}
	for _, l := range []Lang{EN, DE, ES, FR, IT, NL, PL, PT} {
		check(string(l), categoryWords(catalogs[l].Cards))
	}
	n := 0
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for lang, lines := range m {
			n++
			for _, k := range append(categoryLineKeys, "Replying") {
				if lines[k] == "" {
					t.Errorf("%s: no %s", lang, k)
				}
			}
			w := Of(Lang(lang))
			if w.CatMoney != lines["CatMoney"] || w.GroupAsksFirst != lines["GroupAsksFirst"] {
				t.Errorf("%s: its Card reads %q, %q, not its own words", lang, w.CatMoney, w.GroupAsksFirst)
			}
			check(lang, categoryWords(w.Cards))
		}
	}
	if n != 35 {
		t.Errorf("%d languages beyond the eight, want 35", n)
	}
	check("pt-BR", categoryWords(Of("pt-BR").Cards))
}
