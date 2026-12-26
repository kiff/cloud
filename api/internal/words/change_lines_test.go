package words

import "testing"

// Each language KIFF has says a change in words of its own, all three, and none in English's.
func TestEveryLanguageSaysWhatAChangeTakesAwayAndLeaves(t *testing.T) {
	langs := []Lang{}
	for l := range catalogs {
		langs = append(langs, l)
	}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for l := range variantBase {
		langs = append(langs, l)
	}
	for _, l := range langs {
		w, c := Of(l), Of(l).change()
		if c.noLonger == "" || c.asBefore == "" || c.everythingElse == "" {
			t.Errorf("%s: %+v", l, c)
		}
		if l != EN && c == changeLines[EN] {
			t.Errorf("%s says it in English", l)
		}
		if w.NoLonger("X") != c.noLonger+w.LabelSep+"X" || w.AsBefore("X") != "X"+w.LabelSep+c.asBefore {
			t.Errorf("%s: %q, %q", l, w.NoLonger("X"), w.AsBefore("X"))
		}
	}
	if got := Of("fr").AsBefore("Stripe") + "|" + Of("ja").NoLonger("X") + "|" + Of(EN).RestAsBefore(); got != "Stripe : comme avant|なくなるもの：X|Everything else: as before" {
		t.Error(got)
	}
}
