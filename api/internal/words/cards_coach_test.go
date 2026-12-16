package words

import (
	"strings"
	"testing"
)

// The ceiling "Coach's listed tools" is signed in words, in every language
// KIFF's Cards are worded in, and its history says each tool added inside
// it, by name.
func TestCoachsOwnToolsAreWordedInEveryCardLanguage(t *testing.T) {
	for _, lang := range []Lang{EN, DE, ES, FR, IT, NL, PL, PT} {
		w := Of(lang)
		if w.CoachOwnToolsTitle == "" || w.CoachOwnToolsLine == "" || w.CoachToolAdded == nil {
			t.Errorf("%s: Coach's own tools aren't worded", lang)
			continue
		}
		if lang != EN && (w.CoachOwnToolsLine == en.CoachOwnToolsLine || w.CoachOwnToolsTitle == en.CoachOwnToolsTitle) {
			t.Errorf("%s: Coach's own tools read English", lang)
		}
		if !strings.Contains(w.CoachToolAdded("web_read"), "web_read") {
			t.Errorf("%s: the added tool isn't named: %q", lang, w.CoachToolAdded("web_read"))
		}
	}
}
