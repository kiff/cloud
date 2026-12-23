package words

import "testing"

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

// What a yes hands over is said in every language KIFF writes to people in, in that language: an ask that only says
// "each call asks" doesn't say who gets the links.
func TestEveryLanguageSaysWhatAHandOverGives(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	seen := map[string]Lang{}
	for _, l := range langs {
		line := Of(l).HeldHandOver()
		if had, twice := seen[line]; line == "" || twice {
			t.Errorf("%s: %q, the same as %q", l, line, had)
		}
		seen[line] = l
	}
}
