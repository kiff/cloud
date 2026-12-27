package words

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Every language that has the line has each of its words, and one that has none reads English.
func TestWhoseRecordIsReadIsSaid(t *testing.T) {
	for l, m := range othersRecord {
		if len(m) != 5 || strings.Count(m["line"], "%s") != 1 {
			t.Errorf("%s: %v", l, m)
		}
		for _, a := range contract.Abouts() {
			if a == contract.AboutPayer {
				continue // a line of its own, below
			}
			if got := Of(l).OthersRecord(a); m[a] == "" || !strings.Contains(got, m[a]) || strings.Contains(got, "%") {
				t.Errorf("%s: %s: %q", l, a, got)
			}
		}
	}
	if got := Of(EN).OthersRecord("pay ids bank"); got != "Reads other people's pay, ID numbers, bank details" {
		t.Error(got)
	}
	for _, v := range []string{"", "salary", "bank pay", "pay payer"} {
		if got := Of(EN).OthersRecord(v); got != "" {
			t.Errorf("%q: %q", v, got)
		}
	}
}

// Who paid a payment is said in a sentence of its own, by each language that says the others.
func TestWhoPaidIsSaid(t *testing.T) {
	if len(readsWhoPaid) != len(othersRecord) || len(readsWhoPaid) < 49 {
		t.Fatalf("%d languages say who paid, and %d the others", len(readsWhoPaid), len(othersRecord))
	}
	for l := range othersRecord {
		if got := Of(l).OthersRecord(contract.AboutPayer); got == "" || got != readsWhoPaid[l] || strings.Contains(got, "%") || l != EN && got == readsWhoPaid[EN] {
			t.Errorf("%s: %q", l, got)
		}
	}
	if got := Of(EN).OthersRecord(contract.AboutPayer); got != "Reads who paid: their name, contact details, and their card's brand, last four digits and expiry date" {
		t.Error(got)
	}
}

// Invariant: a language's words are made once, and what a waiting call is drawn with is looked up
// Category: availability
// Attack: a list of waiting calls, in any language, where each call's line works out again what a language holds
// Refused: no line of a call builds one, so a long list costs no more than its own words
func TestALanguagesWordsAreMadeOnce(t *testing.T) {
	langs := []Lang{EN}
	for l := range othersRecord {
		langs = append(langs, l)
	}
	for l := range EmailMore {
		langs = append(langs, Lang(l))
	}
	for l := range variantBase {
		langs = append(langs, l)
	}
	for _, l := range langs {
		w := Of(l)
		if n := testing.AllocsPerRun(10, func() { Of(l) }); n > 2 {
			t.Errorf("%s: its words are made again at each call: %v allocations", l, n)
		}
		// Each line that's read from a table by language, as a list of waiting calls and a Card ask for them.
		for name, line := range map[string]func(){
			"no such look": func() { w.OthersRecord("") }, "somebody else's record": func() { w.OthersRecord("bank health") },
			"an install": func() { w.HeldInstall() }, "a page's form": func() { w.HeldFormSentTo("https://a.example", "https://b.example") },
			"a category": func() { w.KindIn("read", "", []string{"Outlook"}) }, "Coach's tools": func() { w.CoachTools() },
			"an hour's place": func() { w.zoneLang() },
		} {
			if n := testing.AllocsPerRun(10, line); n > 60 {
				t.Errorf("%s: %s costs %v allocations", l, name, n)
			}
		}
	}
}
