package words

import (
	"sort"
	"strings"
	"testing"
	"unicode"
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

// A call no review classed is held as one that can't be undone, and its line
// says only what KIFF knows: that it can't tell what the call does. It never
// says that the call can't be undone. A tool somebody did read and class as
// one that can't be undone goes on saying so, on its Card's line.
func TestAnUnreviewedCallIsNeverSaidToBeOneThatCantBeUndone(t *testing.T) {
	if line := en.HeldUnknownMoney; strings.Contains(line, "can't be undone") || !strings.HasPrefix(line, "KIFF can't tell what this does") {
		t.Errorf("the held reason claims what KIFF doesn't know: %q", line)
	}
	if line := en.OwnerAsks[OwnerAskUnknownMoney]; line != en.HeldUnknownMoney {
		t.Errorf("the ask's reason %q isn't the held reason %q", line, en.HeldUnknownMoney)
	}
	if !strings.Contains(en.OpensIrreversible, "can't be undone") {
		t.Errorf("a reviewed tool that can't be undone no longer says so on its Card: %q", en.OpensIrreversible)
	}
	if strings.Contains(en.OwnerAsks[OwnerAskEachCall], "can tell") {
		t.Errorf("a reviewed call's ask says what KIFF can't tell: %q", en.OwnerAsks[OwnerAskEachCall])
	}
}

// A line whose first word is written in capitals, as KIFF is, keeps it when
// it's lowered into a clause; every other line starts lower case there.
func TestLoweredKeepsANameInCapitals(t *testing.T) {
	for in, want := range map[string]string{
		"KIFF can't tell what this does": "KIFF can't tell what this does",
		"Το KIFF δεν μπορεί":             "το KIFF δεν μπορεί",
		"A KIFF nem tudja":               "a KIFF nem tudja",
		"This waits":                     "this waits",
		"これは":                            "これは",
		"":                               "",
	} {
		if got := lowered(in); got != want {
			t.Errorf("lowered(%q) = %q, want %q", in, got, want)
		}
	}
	for _, m := range []map[string]EmailLines{emailCardLinesMore, emailCardLinesEU, emailCardLinesRest} {
		for code := range m {
			w, _ := emailWordsFor(Lang(code))
			ask := w.OwnerAsks[OwnerAskUnknownMoney]
			r := []rune(ask)
			if len(r) > 1 && unicode.IsLower(r[0]) && unicode.IsUpper(r[1]) {
				t.Errorf("%s: the ask's reason starts %q", code, string(r[:4]))
			}
		}
	}
}
