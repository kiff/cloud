package handlers

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// A recipient off the Card reads as the string KIFF matched in every language,
// not only English: a look-alike letter is quoted as its escape, never drawn as
// the Latin letter, so a French or German owner can't read the listed address
// while the call goes to the look-alike.
func TestAResourceReasonEscapesALookAlikeInEveryLanguage(t *testing.T) {
	b := map[string]any{"outcome": string(mandate.OutcomeResourceOutside), "resource": "to", "value": "op\u0435rator@desk.example"}
	for _, l := range words.All {
		if l == words.EN {
			if got := wordsIn(string(l)).ResourceNotOnCard("to", "op\u0435rator@desk.example"); !strings.Contains(got, `op\u0435rator`) || strings.ContainsRune(got, '\u0435') {
				t.Errorf("en: %q", got)
			}
			continue
		}
		got := resourceReasonIn(b, string(l))
		if !strings.Contains(got, `op\u0435rator@desk.example`) || strings.ContainsRune(got, '\u0435') {
			t.Errorf("%s: %q", l, got)
		}
	}
}
