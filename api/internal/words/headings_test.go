package words

import (
	"testing"
	"unicode"
	"unicode/utf8"
)

// Each group has its heading in every language KIFF writes to people in, in that language, and none is cut or left in lower case.
func TestEachGroupHasItsHeadingInEveryLanguage(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL, "pt-BR"}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	if len(langs) != 49 {
		t.Fatalf("%d languages", len(langs))
	}
	for _, l := range langs {
		seen := map[string]string{}
		for _, group := range []string{"goes_ahead", "asks_first", "hands_to_you", "cant"} {
			got := Of(l).GroupHeading(group)
			first, _ := utf8.DecodeRuneInString(got)
			if got == "" || seen[got] != "" || unicode.IsLower(first) && unicode.ToTitle(first) != first || l != EN && got == Of(EN).GroupHeading(group) {
				t.Errorf("%s, %s: %q", l, group, got)
			}
			seen[got] = group
		}
	}
	if got := Of(EN).GroupHeading("goes_ahead") + Of("ka").GroupHeading("cant") + Of(FR).GroupHeading("asks_first") + Of(EN).GroupHeading("else"); got != "Goes aheadარ შეუძლიაVous demande d'abord" {
		t.Errorf("%q", got)
	}
}
