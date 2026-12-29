package words

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// heldLanguages are the eight, pt-BR and every language beyond them that has the held lines.
func heldLanguages() []Lang {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL}
	for l := range recordsOutOneVariant {
		langs = append(langs, l)
	}
	return langs
}

// Every language that names what a held call sends has its three sentences, each with every part filled: the values as they're
// shown, the count of the others and the site, and no part left over.
func TestHeldSendsInEveryLanguage(t *testing.T) {
	for _, l := range heldLanguages() {
		w := Of(l)
		for _, values := range [][]string{{"INV-2041"}, {"INV-2041", "INV-2042"}, {"INV-2041", "INV-2042", "INV-2043"}} {
			line := w.HeldSends(values, "shop.example")
			if line == "" {
				t.Errorf("%s: no line for %d values", l, len(values))
				continue
			}
			if strings.Contains(line, "%!") || strings.Contains(line, "%s") || strings.Contains(line, "%d") {
				t.Errorf("%s: %q has a part that wasn't filled", l, line)
			}
			if !strings.Contains(line, "INV-2041") || !strings.Contains(line, "shop.example") {
				t.Errorf("%s: %q doesn't name the first value and the site", l, line)
			}
			if len(values) == 2 && !strings.Contains(line, "INV-2042") {
				t.Errorf("%s: %q doesn't name the second value", l, line)
			}
			if len(values) == 3 && (!strings.Contains(line, "2") || strings.Contains(line, "INV-2043")) {
				t.Errorf("%s: %q should count the others, not name them", l, line)
			}
		}
	}
}

// Every such language says, in its own words, why a tool that KIFF knows better since the Card was signed asks: never English
// outside English, and the three kinds apart.
func TestHeldLearnedSinceInEveryLanguage(t *testing.T) {
	for _, l := range heldLanguages() {
		w := Of(l)
		seen := map[string]bool{}
		for _, class := range []string{contract.ClassMoney, contract.ClassDelete, contract.ClassIrreversible} {
			line := w.HeldLearnedSince(class)
			if line == "" {
				t.Errorf("%s: no line for %s", l, class)
				continue
			}
			if l != EN && line == en.HeldLearnedSince(class) {
				t.Errorf("%s: %s reads English", l, class)
			}
			if seen[line] {
				t.Errorf("%s: two kinds share %q", l, line)
			}
			seen[line] = true
			if !strings.Contains(line, "KIFF") || strings.HasSuffix(line, ".") {
				t.Errorf("%s: %q should name KIFF and end with no period", l, line)
			}
		}
	}
}
