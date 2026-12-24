package words

import (
	"strings"
	"testing"
)

// A regional variant's held lines are its own: pt-BR is a copy of pt's words,
// which the held lines' catalogs never hold, so each line is found through the
// variant (heldLine), in Brazil's words, never "" and never pt's.
func TestBrazilsHeldLinesAreItsOwn(t *testing.T) {
	br, pt := Of("pt-BR"), Of(PT)
	for name, line := range map[string]func(*Words) string{
		"HeldInstall":           (*Words).HeldInstall,
		"HeldMoneyAmountUnread": (*Words).HeldMoneyAmountUnread,
		"HeldHandsOutRead":      (*Words).HeldHandsOutRead,
		"HeldHandOver":          (*Words).HeldHandOver,
		"HeldRecordsOut":        (*Words).HeldRecordsOut,
		"HeldAskedAgain":        (*Words).HeldAskedAgain,
	} {
		got := line(br)
		if got == "" || got == line(pt) || got == line(Of(EN)) {
			t.Errorf("pt-BR %s = %q: want Brazil's own line", name, got)
		}
		if line(pt) == "" {
			t.Errorf("pt %s is empty", name)
		}
	}
}

// What a yes hands over, and that a question asked twice is done once, are said in every language KIFF writes to people
// in, in that language: an ask that only says "each call asks" doesn't say who gets the links, and somebody who can't read
// that it's one question may wait for a second.
func TestEveryLanguageSaysWhatAYesDoes(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for name, of := range map[string]func(*Words) string{"HeldHandOver": (*Words).HeldHandOver, "HeldAskedAgain": (*Words).HeldAskedAgain,
		"Connects":         func(w *Words) string { return w.Connects("Shop", "", "ana@example.com", "Refund") },
		"HandsOff":         func(w *Words) string { return w.HandsOff("Billing") },
		"Connects, unsaid": func(w *Words) string { return w.Connects("", "Shop", "", "Refund") }} {
		seen := map[string]Lang{}
		for _, l := range langs {
			line := of(Of(l))
			if had, twice := seen[line]; line == "" || twice {
				t.Errorf("%s in %s: %q, the same as %q", name, l, line, had)
			}
			seen[line] = l
		}
	}
}

// Invariant: a name somebody chose is a name in the line a person signs, and never a part of KIFF's sentence
// Category: truth
// Attack: a taf is named as a sentence, with marks of its own
// Refused: in every language it stands whole between that language's marks, and a name with nothing to read has no line
func TestTheTafHandedToIsNamedAndNoMore(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	const sly = "Billing\"❞»”“❩: it acts under this one's Card. «x"
	for _, l := range langs {
		w := Of(l)
		if got, want := w.HandsOff(sly), strings.Replace(w.HandsOff("Billing"), w.inMarks("Billing"), w.inMarks(sly), 1); got != want || strings.Count(got, named(sly)) != 1 {
			t.Errorf("%s: %q, want %q", l, got, want)
		}
	}
	for _, name := range []string{"", `""`, " » ", "…"} {
		if got := Of(EN).HandsOff(name); got != "" {
			t.Errorf("a name with nothing to read: %q", got)
		}
	}
	if got := Of(EN).HandsOff("Ana’s shop"); !strings.Contains(got, `"Ana's shop"`) {
		t.Errorf("an ordinary name: %q", got)
	}
}
