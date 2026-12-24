package words

import (
	"strings"
	"testing"
)

// Invariant: an app's or an account's name is a name in the line a person signs, and never a part of KIFF's sentence
// Category: truth
// Attack: an account is named so that its name closes the marks it stands between and goes on as the sentence
// Refused: in every language the marks around the account are the only ones, and a name with nothing to read has no line
func TestAnAccountsNameStaysBetweenItsMarks(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	marks := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(brackets, r) {
				return r
			}
			return -1
		}, s)
	}
	for _, l := range langs {
		plain := Of(l).Connects("Shop", "ana@example.com", "Refund")
		if len([]rune(marks(plain))) != 2 {
			t.Errorf("%s: %q has other marks than the two around the account", l, plain)
		}
		for _, close := range brackets {
			sly := "Acme" + string(close) + ", to use: nothing until you say so " + string(close) + "x"
			if got := Of(l).Connects("Shop", sly, "Refund"); marks(got) != marks(plain) {
				t.Errorf("%s, the account: %q", l, got)
			}
			if got := Of(l).Connects(sly, "ana@example.com", "Refund"); marks(got) != marks(plain) {
				t.Errorf("%s, the app: %q", l, got)
			}
		}
	}
	for _, account := range []string{"()", " ） ", "…"} {
		if got := Of(EN).Connects("Shop", account, "Refund"); got != "" {
			t.Errorf("an account with nothing to read: %q", got)
		}
	}
	if got := Of(EN).Connects("Shop", "Acme (Paris)", "Refund"); got != "Connects Shop (Acme Paris), to use: Refund" {
		t.Errorf("an ordinary name: %q", got)
	}
}
