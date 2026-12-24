package words

import (
	"strings"
	"testing"
)

// Invariant: a figure its owner gave in words stands beside those words, as a quote and as no part of what KIFF says
// Category: truth
// Attack: a quote holds a line break, marks of its own, signs that turn text around, or a sentence of KIFF's
// Refused: in every language it's one line, with one pair of KIFF's own marks and the term whole after it
func TestAFigureSaidInWordsStandsBesideThem(t *testing.T) {
	const term = "3 calls a day, then calls are refused"
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for _, l := range langs {
		w := Of(l)
		line := w.SaidInWords("three times a day", term)
		if strings.Count(line, "three times a day") != 1 || !strings.HasSuffix(line, term) || line == w.Suggested(term) {
			t.Errorf("%s: %q", l, line)
		}
		// A language whose Card lines aren't all written reads each of them in English.
		if english := w.Suggested(term) == Of(EN).Suggested(term); l != EN && !english && line == Of(EN).SaidInWords("three times a day", term) {
			t.Errorf("%s: it's English", l)
		}
		for _, sly := range []string{"three\ntimes a day", "three\u202e times\u2069 a day", "\"three” times» a day\"", "three: times; a (day)"} {
			if got := w.SaidInWords(sly, term); got != line {
				t.Errorf("%s: %q is written %q, want %q", l, sly, got, line)
			}
		}
		if got := w.SaidInWords(" …\n\u202e", term); got != "" {
			t.Errorf("%s: nothing to read, and it says %q", l, got)
		}
	}
	if got, want := Of(EN).SaidInWords("three times a day", term), `Your words "three times a day": `+term; got != want {
		t.Errorf("%q; want %q", got, want)
	}
	if got, want := Of("ja").SaidInWords("一日三回まで", term), "あなたの言葉「一日三回まで」："+term; got != want {
		t.Errorf("%q; want %q", got, want)
	}
}
