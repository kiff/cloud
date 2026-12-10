package words

import (
	"strings"
	"testing"
)

// A row in Activity reads "Not sent · <reason>", so the reasons are lines of the activity group: a language's
// Activity is all its own words or all English, never a sentence in one and its reason in the other.
func TestReasonsAreActivityLines(t *testing.T) {
	for code := range Of(EN).Reasons {
		if g := lineGroup("Reasons." + code); g != groupActivity {
			t.Errorf("Reasons.%s is in group %q, want %q", code, g, groupActivity)
		}
	}
}

// TestEachWholeActivityHasItsReasons: where a language's activity group is whole, every reason is its own line,
// differs from English and reaches Words; where it isn't, every reason stays English.
func TestEachWholeActivityHasItsReasons(t *testing.T) {
	en := Of(EN)
	whole := 0
	for l, lines := range EmailMore {
		w := Of(Lang(l))
		if _, isVariant := variantBase[Lang(l)]; isVariant {
			continue
		}
		if !groupComplete(lines, groupActivity) {
			for code, e := range en.Reasons {
				if w.Reasons[code] != e {
					t.Errorf("%s: activity isn't whole, yet Reasons.%s reads %q", l, code, w.Reasons[code])
				}
			}
			continue
		}
		whole++
		for code, e := range en.Reasons {
			got := w.Reasons[code]
			if got != lines["Reasons."+code] || got == e || strings.TrimSpace(got) == "" {
				t.Errorf("%s: Reasons.%s reads %q", l, code, got)
			}
		}
	}
	if whole < 3 {
		t.Errorf("%d languages have a whole activity group, want at least ar, he and ur", whole)
	}
}
