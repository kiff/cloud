package words

import (
	"testing"
	"unicode"
)

// opensOrCloses says whether r is a mark a line may stand a name between, or a character nobody sees.
func opensOrCloses(r rune) bool {
	return r == '"' || r == '＂' || unicode.In(r, unicode.Ps, unicode.Pe, unicode.Pi, unicode.Pf, unicode.Cf)
}

// Invariant: a name from outside KIFF is a name in a line a person signs, whatever is in it
// Category: truth
// Refused: every mark that opens or closes, of any script, and every character nobody sees; a name with nothing to read
func TestANameIsWrittenAsAName(t *testing.T) {
	for _, kind := range []*unicode.RangeTable{unicode.Ps, unicode.Pe, unicode.Pi, unicode.Pf, unicode.Cf} {
		each := func(lo, hi, stride rune) {
			for r := lo; r <= hi; r += stride {
				if got := named("Acme" + string(r) + "x"); r != '’' && got != "Acmex" {
					t.Errorf("%U stays in %q", r, got)
				}
			}
		}
		for _, x := range kind.R16 {
			each(rune(x.Lo), rune(x.Hi), rune(x.Stride))
		}
		for _, x := range kind.R32 {
			each(rune(x.Lo), rune(x.Hi), rune(x.Stride))
		}
	}
	// The ones that were found, by name.
	for _, r := range []rune{'(', '）', '❩', '⦆', '〕', '﹚', '⁾', '﴾', '】', '｠', '»', '」', '"', '\u202e', '\u2067', '\u200b'} {
		if got := named("Acme" + string(r) + "x"); got != "Acmex" {
			t.Errorf("%U stays in %q", r, got)
		}
	}
	for given, want := range map[string]string{"Ana’s shop": "Ana's shop", "Acme (Paris)": "Acme Paris", "ana@example.com": "ana@example.com", " 東京  支店 ": "東京 支店", "a\nb": "a b", "()": "", "…": "", "": ""} {
		if got := named(given); got != want {
			t.Errorf("%q is written %q, want %q", given, got, want)
		}
	}
}

// In every language the line for a connection has its own two marks and no others, whoever named the account and the app.
func TestAConnectionsLineHasOnlyItsOwnMarks(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	marks := func(s string) (n int) {
		for _, r := range s {
			if opensOrCloses(r) {
				n++
			}
		}
		return n
	}
	for _, l := range langs {
		w := Of(l)
		for _, name := range []string{"Acme", "Ac(me) «x» ❨y❩ \u202ez"} {
			if got := w.Connects(name, name, "Refund"); got == "" || marks(got) != 2 {
				t.Errorf("%s: %q", l, got)
			}
		}
	}
	if got := Of(EN).Connects("Shop", "()", "Refund"); got != "" {
		t.Errorf("an account with nothing to read: %q", got)
	}
}
