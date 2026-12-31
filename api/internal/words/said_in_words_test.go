package words

import (
	"strings"
	"testing"
	"unicode"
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

// Invariant: a figure its owner typed in money is said back as they typed it, sign and all, and no other sign with it
// Category: truth
// Attack: a quote brings a sign that a line stands between, or one that reads as a part of KIFF's sentence
// Refused: of the signs a name has none of, a currency's and a percent's alone stay in the quote, with a colon between two
// digits, as in what a step does; and in a name none of them
func TestAQuoteKeepsItsCurrencysSign(t *testing.T) {
	const term = "€410 in total a day, then calls are refused"
	for said, want := range map[string]string{
		"never more than €410 a day in all": `Your words "never more than €410 a day in all": ` + term,
		"nie mehr als 200 €":                `Your words "nie mehr als 200 €": ` + term,
		"never more than 10% a day":         `Your words "never more than 10% a day": ` + term,
		"€400–€500 a day":                   `Your words "€400-€500 a day": ` + term,
		"not between 22:30 and 07：00: ask":  `Your words "not between 22:30 and 07:00 ask": ` + term,
		"at 5: x, a∶b":                      `Your words "at 5 x, a b": ` + term,
		"$5\u202e at “most”; (£3)":          `Your words "$5 at most £3": ` + term,
	} {
		if got := Of(EN).SaidInWords(said, term); got != want {
			t.Errorf("%q; want %q", got, want)
		}
	}
	if got := Of(EN).SaidInWords("€", term); got != "" {
		t.Errorf("a sign alone says %q", got)
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		keeps := Of(EN).SaidInWords("a"+string(r)+"b", "x") != Of(EN).SaidInWords("a b", "x") && Of(EN).SaidInWords("a"+string(r)+"b", "x") != Of(EN).SaidInWords("ab", "x")
		if keeps && named("a"+string(r)+"b") != "a"+string(r)+"b" && !unicode.Is(unicode.Sc, r) && !unicode.Is(unicode.Pd, r) && !strings.ContainsRune("’ʼʻ׳%％﹪٪‰\u2212", r) {
			t.Errorf("%U stays in a quote", r)
		}
	}
	for title, want := range map[string]string{
		"Make a 50% off coupon for two months":   "Make a 50% off coupon for two months",
		"Refund up to €50":                       "Refund up to €50",
		"Remind them 5–10 days before, at 9:30":  "Remind them 5-10 days before, at 9:30",
		"Refund (all) \"now\": KIFF asks nobody": "Refund all now KIFF asks nobody",
		"%":                                      "",
	} {
		if got := Titled(title, 100); got != want {
			t.Errorf("what a step does, %q, is written %q, want %q", title, got, want)
		}
	}
	if got := Titled("Make a 50% off coupon", 11); got != "Make a 50%…" {
		t.Errorf("cut: %q", got)
	}
	if got := named("€uro shop"); got != "uro shop" {
		t.Errorf("a name keeps %q", got)
	}
}
