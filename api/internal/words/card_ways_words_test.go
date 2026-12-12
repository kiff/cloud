package words

import (
	"strings"
	"testing"
	"unicode"
)

// The ways a Card's purchase rule allows read to whoever signs it, whoever
// they are: where "you pay yourself" would need a word for one gender
// (Macedonian "сам" or "сама", Latvian "pats" or "pati"), the line says it without one, and every
// language beyond the eight has the prefix and each way.
func TestCardWaysReadToAnyone(t *testing.T) {
	forOneGender := map[string][]string{"mk": {"сам", "сама"}, "lv": {"pats", "pati"}}
	n := 0
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for lang, lines := range m {
			n++
			for _, k := range []string{"PaysOnly", "PayWays.shop_system", "PayWays.card_on_page", "PayWays.chrome_ready", "PayWays.shop_page"} {
				v := lines[k]
				if v == "" {
					t.Errorf("%s: no %s", lang, k)
				}
				for _, w := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) }) {
					for _, g := range forOneGender[lang] {
						if w == g {
							t.Errorf("%s, %s: %q says %q", lang, k, v, g)
						}
					}
				}
			}
		}
	}
	if n != 35 {
		t.Errorf("%d languages beyond the eight, want 35", n)
	}
}
