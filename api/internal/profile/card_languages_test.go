package profile

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/words"
)

// TestEveryCardLanguageHasItsLinesAround: a language KIFF writes a profile's card in (phrases) is one whose reader gets
// the rest of the Card in it too: its terms, what each call did and why one was held or refused, and the reasons. Asked
// for in that language, the lines are that language's, and each group the Card reads is whole, so no reader gets a card
// in their language with everything around it in English.
func TestEveryCardLanguageHasItsLinesAround(t *testing.T) {
	for _, tag := range slices.Sorted(func(yield func(string) bool) {
		for l := range phrases {
			if !yield(l) {
				return
			}
		}
	}) {
		if tag == English {
			continue
		}
		l := words.LinesFromHeader(tag)
		if l == words.EN {
			t.Errorf("%s: a card is written in it, and its lines are English", tag)
			continue
		}
		for _, group := range []string{"cards", "cardlines", "activity"} {
			if !words.EmailGroupComplete(l, group) {
				t.Errorf("%s (%s): a card is written in it, and its %q lines aren't whole", tag, l, group)
			}
		}
	}
}
