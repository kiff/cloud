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

// wholeActivity are the languages whose Activity group is all their own words: a person who reads their Card in one
// of them reads its Activity rows and refusals in it too. A line left out would make the language fall back to English
// as a whole without a word, so the list pins them.
var wholeActivity = []string{"ar", "he", "ur", "bg", "ca", "cs", "el", "et", "hr", "hu", "lt", "lv", "ro", "sk", "sl", "ja", "ko", "zh", "tr", "id", "vi", "th", "hi", "az", "bn", "hy", "ka", "km", "lo", "mk", "mn", "ne", "sq", "sr", "tk"}

// TestWholeActivityStaysWhole: each language in wholeActivity has every Activity line, so none falls back to English.
func TestWholeActivityStaysWhole(t *testing.T) {
	for _, l := range wholeActivity {
		if !groupComplete(EmailMore[l], groupActivity) {
			t.Errorf("%s: the Activity group isn't whole, so its rows and refusals would read English", l)
		}
	}
}
