package words

import (
	"slices"
	"testing"
)

// Every language of emailCardLinesRest carries the same lines: a language that
// comes in with some of them would draw the rest of a Card in another language.
func TestEveryCardLinesRestLanguageIsWhole(t *testing.T) {
	var first string
	var want []string
	for _, lang := range slices.Sorted(func(yield func(string) bool) {
		for l := range emailCardLinesRest {
			if !yield(l) {
				return
			}
		}
	}) {
		var keys []string
		for k := range emailCardLinesRest[lang] {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if want == nil {
			first, want = lang, keys
			continue
		}
		for _, k := range want {
			if !slices.Contains(keys, k) {
				t.Errorf("%s: no %s, which %s has", lang, k, first)
			}
		}
		for _, k := range keys {
			if !slices.Contains(want, k) {
				t.Errorf("%s: %s, which %s hasn't", lang, k, first)
			}
		}
	}
}
