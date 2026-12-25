package cardwords

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/words"
)

// Each category line is the category's name labelled with its group's words,
// with the language's own separator, and the unclear line is its whole
// sentence. In every language.
func TestCategoryLinesInWords(t *testing.T) {
	lines := []cardlines.Line{
		{Group: cardlines.GoesAhead, Category: "read"},
		{Group: cardlines.AsksFirst, Category: "change"},
		{Group: cardlines.HandsToYou, Category: cardlines.Identity},
		{Group: cardlines.Cant, Category: "money"},
		{Group: cardlines.Cant, Category: "closed"},
		{Group: cardlines.AsksFirst, Category: "unclear"},
	}
	en := words.Of(words.EN)
	got, err := CategoryWords(lines, false, en)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Read or navigate, results pages included: goes ahead",
		"Change something: asks you first",
		"Sign in or identity: hands to you",
		"Money: can't",
		"It can't send, change or share anything else.",
		"If it can't tell what a step would do, it asks you first.",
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
		got, err := CategoryWords(lines, false, w)
		if err != nil || len(got) != len(lines) {
			t.Fatalf("%s: %q %v", l, got, err)
		}
		if got[0] != w.CatRead+w.LabelSep+w.GroupGoesAhead || got[3] != w.CatMoney+w.LabelSep+w.GroupCant || got[5] != w.LineUnclearAsks {
			t.Errorf("%s: %q", l, got)
		}
	}
	// A line KIFF has no words for is an error, never a guessed line.
	if _, err := CategoryWords([]cardlines.Line{{Group: "maybe", Category: "read"}}, false, en); err == nil {
		t.Error("an unknown group was worded")
	}
	if _, err := CategoryWords([]cardlines.Line{{Group: cardlines.Cant, Category: "teleport"}}, false, en); err == nil {
		t.Error("an unknown category was worded")
	}
	// From what the Cards open to the words: a read running within its figures goes ahead.
	drawn, _ := cardlines.Draw([]cardlines.Tool{{Category: "read"}})
	if got, _ := CategoryWords(drawn, false, en); len(got) == 0 || got[0] != "Read or navigate, results pages included: goes ahead" {
		t.Errorf("one read: %q", got)
	}
}

// A line that names its apps says them inside the sentence, and a delete is called one. A language without those words
// yet keeps its own words for the kind, with the apps after them: never English, and never a line with no app.
func TestALineInWordsNamesItsApps(t *testing.T) {
	lines := []cardlines.Line{
		{Group: cardlines.GoesAhead, Category: "read", Apps: []string{"Outlook"}},
		{Group: cardlines.GoesAhead, Category: "change", Apps: []string{"Google Calendar", "Google Sheets"}},
		{Group: cardlines.AsksFirst, Category: "change", Act: cardlines.Delete, Apps: []string{"Google Calendar"}},
		{Group: cardlines.AsksFirst, Category: "change", Act: cardlines.Delete},
		{Group: cardlines.AsksFirst, Category: cardlines.DataOut, Apps: []string{"Google Calendar"}},
		{Group: cardlines.AsksFirst, Category: "change", Tool: "Move an event", Apps: []string{"Google Calendar"}},
	}
	for lang, want := range map[words.Lang][]string{
		words.EN: {"Read in Outlook: goes ahead", "Add or change something in Google Calendar, Google Sheets: goes ahead", "Delete something in Google Calendar: asks you first",
			"Delete something: asks you first", "Share something, or invite someone or let them in, with Google Calendar: asks you first", "Move an event · Google Calendar: asks you first"},
		words.ES: {"Leer en Outlook: sigue sin preguntar", "Añadir o cambiar algo en Google Calendar, Google Sheets: sigue sin preguntar", "Borrar algo en Google Calendar: te pregunta primero",
			"Borrar algo: te pregunta primero", "Compartir algo, o invitar o dar acceso a alguien, con Google Calendar: te pregunta primero", "Move an event · Google Calendar: te pregunta primero"},
	} {
		if got, err := CategoryWords(lines, false, words.Of(lang)); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v\n%q\nwant\n%q", lang, err, got, want)
		}
	}
	for _, lang := range []words.Lang{words.DE, words.FR, words.IT, words.NL, words.PL, words.PT, "pt-BR", "ja", "ar"} {
		got, err := CategoryWords(lines, false, words.Of(lang))
		if err != nil || len(got) != len(lines) {
			t.Fatalf("%s: %q %v", lang, got, err)
		}
		for i, l := range lines {
			for _, app := range l.Apps {
				if !strings.Contains(got[i], app) {
					t.Errorf("%s: %q doesn't name %s", lang, got[i], app)
				}
			}
			if strings.Contains(got[i], "%s") {
				t.Errorf("%s: %q", lang, got[i])
			}
		}
	}
}

// What a taf can't do is one sentence: "anything" only where every line of a new taf's draft is a look, "anything else"
// everywhere else, and the step it can't tell is the one line folded under Details.
func TestWhatItCantDoIsSaidOfItsOwnLines(t *testing.T) {
	closed := cardlines.Line{Group: cardlines.Cant, Category: "closed"}
	looks := []cardlines.Line{{Group: cardlines.GoesAhead, Category: "read"}, {Group: cardlines.GoesAhead, Category: "search"}, {Group: cardlines.AsksFirst, Category: "read"}, closed}
	last := func(lines []cardlines.Line, revision bool) string {
		got, err := CategoryWords(lines, revision, en)
		if err != nil {
			t.Fatal(err)
		}
		return got[len(got)-1]
	}
	if got := last(looks, false); got != "It can't send, change or share anything." {
		t.Errorf("three looks on a new taf: %q", got)
	}
	if got := last([]cardlines.Line{{Group: cardlines.GoesAhead, Category: "read"}, closed}, true); got != "It can't send, change or share anything else." {
		t.Errorf("a mail that's only read, on a taf with a Card at the door: %q", got)
	}
	out := []cardlines.Line{{Group: cardlines.GoesAhead, Category: "read"}, {Group: cardlines.Cant, Category: cardlines.DataOut, Tool: "Look up a guest"}, closed}
	if got := last(out, false); got != "It can't send, change or share anything else." {
		t.Errorf("a look whose answer can let somebody in: %q", got)
	}
	if !Folded(cardlines.Line{Group: cardlines.Cant, Category: "unclear"}) {
		t.Error("the step it can't tell isn't folded")
	}
	for _, c := range []string{"money", "change", "send", cardlines.DataOut, cardlines.Identity, "closed", "read"} {
		for _, g := range []string{cardlines.GoesAhead, cardlines.AsksFirst, cardlines.HandsToYou, cardlines.Cant} {
			if Folded(cardlines.Line{Group: g, Category: c}) {
				t.Errorf("%s under %s is folded", c, g)
			}
		}
	}
}
