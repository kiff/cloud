package words

import (
	"strings"
	"testing"
	"time"
)

// The plan pickers' lines come from KIFF in the reader's language; one not
// written yet reads English, never an empty line.
func TestPlanWordsAreWholeInEveryLanguage(t *testing.T) {
	for _, h := range []string{"", "en", "fr-FR", "de, en;q=0.5", "ko", "pt-BR", "zz"} {
		w := PlanWordsFor(h)
		if !w.complete() {
			t.Fatalf("%q: incomplete plan words", h)
		}
		if w.Line(3000) == "" || w.Downgrade("Solo", time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)) == "" || w.BilledBy("google") == "" {
			t.Fatalf("%q: an empty line", h)
		}
	}
	en := PlanWordsFor("en")
	if got := en.Line(12000); got != "12,000 credits a month" {
		t.Fatalf("line %q", got)
	}
	if got := en.Downgrade("Solo", time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)); !strings.Contains(got, "Solo") || !strings.Contains(got, "2 January 2027") {
		t.Fatalf("downgrade %q", got)
	}
	for lang, w := range PlanWordsIn {
		if !w.complete() {
			t.Errorf("%s: a line is missing", lang)
		}
	}
	for tag, w := range PlanWordsMore {
		if !w.complete() {
			t.Errorf("%s: a line is missing", tag)
		}
	}
}
