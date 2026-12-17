package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Each category line is the category's name labelled with its group's words,
// with the language's own separator; the unclear line is its whole sentence,
// and a door's line is labelled with the door. In every language.
func TestCategoryLinesInWords(t *testing.T) {
	lines := []CategoryLine{
		{Group: GroupGoesAhead, Category: CategoryRead},
		{Group: GroupAsksFirst, Category: CategoryChange},
		{Group: GroupHandsToYou, Category: CategoryIdentity},
		{Group: GroupCant, Category: CategoryMoney},
		{Group: GroupCant, Category: CategoryClosed},
		{Group: GroupAsksFirst, Category: CategoryUnclear},
		{Group: GroupGoesAhead, Category: CategorySend, Door: "email"},
	}
	en := words.Of(words.EN)
	got, err := CategoryWords(lines, en)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Read or navigate, results pages included: goes ahead",
		"Change something: asks you first",
		"Sign in or identity: hands to you",
		"Money: can't",
		"Anything else that changes something, sends or shares data: can't",
		"If it can't tell what a step would do, it asks you first.",
		"Replying on email: goes ahead",
	}
	if !slices.Equal(got, want) {
		t.Errorf("en:\n%q\nwant\n%q", got, want)
	}
	langs := []words.Lang{words.EN, words.DE, words.FR, words.ES, words.IT, words.PT, words.NL, words.PL, "pt-BR"}
	for tag := range words.EmailMore {
		if words.EmailGroupComplete(words.Lang(tag), "cardlines") {
			langs = append(langs, words.Lang(tag))
		}
	}
	for _, l := range langs {
		w := words.Of(l)
		got, err := CategoryWords(lines, w)
		if err != nil || len(got) != len(lines) {
			t.Fatalf("%s: %q %v", l, got, err)
		}
		if got[0] != w.CatRead+w.LabelSep+w.GroupGoesAhead || got[3] != w.CatMoney+w.LabelSep+w.GroupCant || got[5] != w.LineUnclearAsks ||
			got[6] != w.Replying("email")+w.LabelSep+w.GroupGoesAhead || !strings.Contains(got[6], "email") {
			t.Errorf("%s: %q", l, got)
		}
	}
	// A line KIFF has no words for is an error, never a guessed line.
	if _, err := CategoryWords([]CategoryLine{{Group: "maybe", Category: CategoryRead}}, en); err == nil {
		t.Error("an unknown group was worded")
	}
	if _, err := CategoryWords([]CategoryLine{{Group: GroupCant, Category: "teleport"}}, en); err == nil {
		t.Error("an unknown category was worded")
	}
	// From the Cards to the words, one Card: a read within its count goes ahead.
	g, _ := CategoryGroups([]Card{{OnExceed: "refuse", Grants: []Grant{{Action: "list_orders", Class: mandate.ClassRead}}, Aggregates: count(20)}}, nil, nil)
	if w, _ := CategoryWords(g, en); len(w) == 0 || w[0] != "Read or navigate, results pages included: goes ahead" {
		t.Errorf("one read Card: %q", w)
	}
}
