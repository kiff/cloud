package words

import "testing"

// A Card that refuses past its limits says so after each figure, as a Card
// that asks does: every language KIFF writes Cards in has both halves of its
// own, never English's. A language that lacks one fails here, not on a Card.
func TestEveryLanguageHasTheRefusedHalves(t *testing.T) {
	for _, l := range []Lang{EN, DE, ES, FR, IT, NL, PL, PT} {
		c := catalogs[l].Cards
		if c.MoreRefused == "" || c.ThenRefused == "" {
			t.Errorf("%s: MoreRefused %q, ThenRefused %q", l, c.MoreRefused, c.ThenRefused)
		}
		if l != EN && (c.MoreRefused == en.MoreRefused || c.ThenRefused == en.ThenRefused) {
			t.Errorf("%s: a refused half is English's", l)
		}
	}
	n := 0
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for lang, lines := range m {
			n++
			for _, k := range []string{"MoreRefused", "ThenRefused"} {
				if lines[k] == "" {
					t.Errorf("%s: no %s", lang, k)
				}
			}
			w := Of(Lang(lang))
			if w.MoreRefused != lines["MoreRefused"] || w.ThenRefused != lines["ThenRefused"] {
				t.Errorf("%s: its Card reads %q, %q, not its own words", lang, w.MoreRefused, w.ThenRefused)
			}
		}
	}
	if n != 35 {
		t.Errorf("%d languages beyond the eight, want 35", n)
	}
}

// pt-BR says "você" on every line of a Card: its ask halves are its own, so a
// Card never mixes "pergunta-lhe" with "pergunta a você". Its refused halves
// are pt's, which read the same in Brazil.
func TestPtBRAsksWithVoce(t *testing.T) {
	w := Of("pt-BR")
	for got, want := range map[string]string{
		w.MoreAsksFirst: "; acima disso, pergunta a você primeiro",
		w.ThenAsks:      ", depois pergunta a você",
		w.EachCallAsks:  "Cada chamada pergunta a você primeiro",
		w.MoreRefused:   catalogs[PT].MoreRefused,
		w.ThenRefused:   catalogs[PT].ThenRefused,
	} {
		if got != want {
			t.Errorf("pt-BR: %q, want %q", got, want)
		}
	}
}
