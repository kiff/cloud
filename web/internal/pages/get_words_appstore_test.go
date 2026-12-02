package pages

import (
	"strings"
	"testing"
)

// tafs for iPhone and iPad is on the App Store (2 December 2026): "Get it"'s
// heading names the iPhone, and the line under it the App Store, in every
// language the screen speaks, once a computer can download tafs too.
func TestGetItNamesTheAppStoreInEveryLanguage(t *testing.T) {
	langs := []string{"en"}
	for l := range getByLang {
		langs = append(langs, l)
	}
	for _, l := range langs {
		w := getFor(l)
		if !strings.Contains(w.Big, "iPhon") {
			t.Errorf("%s: Big doesn't name the iPhone (any case form): %q", l, w.Big)
		}
		if !strings.Contains(w.Small, "App Store") || !strings.Contains(w.Small, "iPad") {
			t.Errorf("%s: Small doesn't say iPhone and iPad are on the App Store: %q", l, w.Small)
		}
	}
	if len(langs) < 8 {
		t.Errorf("got %d languages, want the site's 8", len(langs))
	}
}
