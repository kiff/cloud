package words

import (
	"strings"
	"testing"
)

// Invariant: a step whose text may run as a formula is said as that in every language, and never as a delete
// Category: honesty
// Attack: a language with no words of its own for it falls back to the delete's, or names no app
func TestAFormulaIsSaidInEveryLanguage(t *testing.T) {
	check := func(name string, w *Words) {
		in, any := w.KindIn("change", "formula", []string{"Google Sheets"}), w.KindIn("change", "formula", nil)
		if in == "" || any == "" || !strings.Contains(in, "Google Sheets") || strings.Contains(in, "%s") ||
			in == w.KindIn("change", "delete", []string{"Google Sheets"}) || any == w.KindIn("change", "delete", nil) {
			t.Errorf("%s: %q, %q", name, in, any)
		}
	}
	for l, w := range catalogs {
		check(string(l), w)
	}
	if got := Of(EN).KindIn("change", "formula", nil); got != "Add text that may run as a formula" {
		t.Errorf("English: %q", got)
	}
	if got := Of(EN).KindIn("change", "delete", nil); got != "Delete something" {
		t.Errorf("a delete: %q", got)
	}
}
