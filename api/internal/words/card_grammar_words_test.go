package words

import (
	"testing"

	"github.com/kiff/cloud/contract"
)

// Every window KIFF's Card grammar serves has its words in every catalog and
// every further language, so a window added to the grammar can't be served
// before KIFF can word it: a Card using it would draw a raw id.
func TestEveryServedWindowIsWordedInEveryLanguage(t *testing.T) {
	check := func(lang string, w *Words) {
		for _, win := range contract.CardGrammar().Windows {
			if w.WindowAmount[win.ID] == "" || w.WindowCount[win.ID] == "" {
				t.Errorf("%s: window %q has no WindowAmount or WindowCount line", lang, win.ID)
			}
		}
	}
	for lang, w := range catalogs {
		check(string(lang), w)
	}
	for tag := range EmailMore {
		if w, ok := emailWordsFor(Lang(tag)); ok {
			check(tag, w)
		}
	}
}
