package words

import (
	"sort"
	"strings"
	"testing"
)

// Every language that writes a hold's reason writes the unknown-money line:
// the eight as an ask's reason (OwnerAsks) and a held reason, every language
// with the Card's lines as a held reason, each its own, naming KIFF, starting
// as its EachCallAsks starts, and never the each-call line. Its code is one
// KIFF knows, so it never reads as "other".
func TestEveryLanguageSaysKIFFCantTellIfAnUnreviewedCallMovesMoney(t *testing.T) {
	if OwnerAskCode(OwnerAskUnknownMoney) != OwnerAskUnknownMoney {
		t.Fatalf("the code reads as %q", OwnerAskCode(OwnerAskUnknownMoney))
	}
	for _, l := range All {
		w := Of(l)
		ask := w.OwnerAsks[OwnerAskUnknownMoney]
		if ask == "" || !strings.Contains(ask, "KIFF") || ask == w.OwnerAsks[OwnerAskEachCall] || (l != EN && ask == en.OwnerAsks[OwnerAskUnknownMoney]) {
			t.Errorf("%s: the ask's reason is %q", l, ask)
		}
		if w.HeldUnknownMoney != capitalised(ask) {
			t.Errorf("%s: the held reason %q isn't the ask's %q", l, w.HeldUnknownMoney, ask)
		}
	}
	var codes []string
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for code := range m {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) < 35 {
		t.Fatalf("the languages that write the Card's lines: %v", codes)
	}
	for _, code := range codes {
		if !EmailGroupComplete(Lang(code), groupCardLines) {
			t.Errorf("%s: its Card lines are no longer whole", code)
			continue
		}
		w, _ := emailWordsFor(Lang(code))
		line := w.HeldUnknownMoney
		if line == "" || line == en.HeldUnknownMoney || !strings.Contains(line, "KIFF") || line == w.EachCallAsks {
			t.Errorf("%s: the held reason is %q", code, line)
			continue
		}
		if capitalised(line) != line && capitalised(w.EachCallAsks) == w.EachCallAsks && w.EachCallAsks != strings.ToLower(w.EachCallAsks) {
			t.Errorf("%s: %q starts lower case where its EachCallAsks %q doesn't", code, line, w.EachCallAsks)
		}
	}
}
