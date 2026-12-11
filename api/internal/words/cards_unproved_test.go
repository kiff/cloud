package words

import (
	"sort"
	"testing"
)

// A language that writes the Card's lines (email_more_cardlines*.go) writes
// the unproved opening's too, and keeps all its Card lines: an owner never
// reads every line of a Card in their language but the one that says it
// could charge them, and a line missing from the group never sends their
// whole Card back to English.
func TestEveryLanguageWithTheCardsLinesHasTheUnprovedLine(t *testing.T) {
	var codes []string
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for code := range m {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) < 15 {
		t.Fatalf("the languages that write the Card's lines: %v", codes)
	}
	for _, code := range codes {
		if !EmailGroupComplete(Lang(code), groupCardLines) {
			t.Errorf("%s: its Card lines are no longer whole, so its Cards read in English", code)
			continue
		}
		w, _ := emailWordsFor(Lang(code))
		if w.OpensIrreversible == en.OpensIrreversible || w.OpensUnproved == en.OpensUnproved || w.OpensUnproved == w.OpensIrreversible {
			t.Errorf("%s: irreversible %q, unproved %q", code, w.OpensIrreversible, w.OpensUnproved)
		}
	}
	for _, l := range All {
		if w := Of(l); w.OpensUnproved == "" || w.OpensUnproved == w.OpensIrreversible {
			t.Errorf("%s: the unproved line is %q", l, w.OpensUnproved)
		}
	}
}
