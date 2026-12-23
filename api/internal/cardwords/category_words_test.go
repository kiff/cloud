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
		if got[0] != w.CatRead+w.LabelSep+w.GroupGoesAhead || got[3] != w.CatMoney+w.LabelSep+w.GroupCant || got[5] != w.LineUnclearAsks {
			t.Errorf("%s: %q", l, got)
		}
	}
	// A line KIFF has no words for is an error, never a guessed line.
	if _, err := CategoryWords([]cardlines.Line{{Group: "maybe", Category: "read"}}, en); err == nil {
		t.Error("an unknown group was worded")
	}
	if _, err := CategoryWords([]cardlines.Line{{Group: cardlines.Cant, Category: "teleport"}}, en); err == nil {
		t.Error("an unknown category was worded")
	}
	// From what the Cards open to the words: a read running within its figures goes ahead.
	drawn, _ := cardlines.Draw([]cardlines.Tool{{Category: "read"}})
	if got, _ := CategoryWords(drawn, en); len(got) == 0 || got[0] != "Read or navigate, results pages included: goes ahead" {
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
		if got, err := CategoryWords(lines, words.Of(lang)); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v\n%q\nwant\n%q", lang, err, got, want)
		}
	}
	for _, lang := range []words.Lang{words.DE, words.FR, words.IT, words.NL, words.PL, words.PT, "pt-BR", "ja", "ar"} {
		got, err := CategoryWords(lines, words.Of(lang))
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
