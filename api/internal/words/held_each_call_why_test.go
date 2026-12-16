package words

import (
	"strings"
	"testing"
)

// Each held reason is one clause, as every other held reason is (EachCallAsks
// included): no sentence ends inside it, and it has no closing period.
func TestHeldEachCallWhysAreOneClause(t *testing.T) {
	for name, lines := range map[string]map[*Words]string{"handsOutRead": handsOutRead, "recordsOut": recordsOut} {
		for _, line := range lines {
			if strings.Contains(line, ". ") || strings.HasSuffix(line, ".") {
				t.Errorf("%s: %q is more than one clause", name, line)
			}
		}
	}
}

// Polish capitalizes the address form, as every Polish line in KIFF and tafs
// does.
func TestHeldEachCallWhysPolishAddressIsCapitalized(t *testing.T) {
	for _, line := range []string{handsOutRead[&pl], recordsOut[&pl]} {
		for _, f := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' }) {
			for _, lower := range []string{"twój", "twoja", "twoje", "twoich", "twoim", "twoimi", "twojej", "twojego", "ty", "ciebie"} {
				if f == lower {
					t.Errorf("pl: %q writes %q in lower case", line, f)
				}
			}
		}
	}
}
