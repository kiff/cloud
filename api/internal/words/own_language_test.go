package words

import (
	"testing"
	"time"
)

// everyLang are the languages KIFF writes anything in, and one that it doesn't.
func everyLang() []Lang {
	ls := []Lang{"xx"}
	for l := range catalogs {
		ls = append(ls, l)
	}
	for l := range variantBase {
		ls = append(ls, l)
	}
	for l := range EmailMore {
		ls = append(ls, Lang(l))
	}
	return ls
}

// Invariant: a language's words know which language they are, and English's stand for one that has none
// Category: truth
// Attack: a language's words are made with no language on them, so what's kept by language reads as English, or as another's
// Refused: each says its own
func TestALanguagesWordsKnowTheirLanguage(t *testing.T) {
	for _, l := range everyLang() {
		w := Of(l)
		if want := l; w.lang != want && !(w == Of(EN) && w.lang == EN) {
			t.Errorf("%s: its words say they're %q", l, w.lang)
		}
	}
	if w := Of("ja"); w.lang != "ja" || w.OthersRecord("pay") == Of(EN).OthersRecord("pay") {
		t.Errorf("Japanese reads %q", w.OthersRecord("pay"))
	}
}

// Invariant: a line that's kept by language is read by it, and no other language's words are made for it
// Category: load
// Attack: a method finds which language its words are in by making every language's and comparing them, so each held call that's
// drawn costs a fifth of a second and 43 MB
// Refused: a round of every such line stays under a small number of allocations, in each language
func TestALineIsReadByItsLanguage(t *testing.T) {
	const most = 400
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range everyLang() {
		w := Of(l)
		got := testing.AllocsPerRun(2, func() {
			w = Of(l)
			w.OthersRecord("")
			w.OthersRecord("pay ids bank health")
			w.CoachTools()
			w.HeldInstall()
			w.HeldAskedAgain()
			w.KindIn("read", "", []string{"Gmail"})
			w.ZoneTime(paris)
		})
		if got > most {
			t.Errorf("%s: %.0f allocations for seven lines, at most %d", l, got, most)
		}
	}
}
