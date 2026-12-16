package words

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Card is masculine in European Portuguese ("o seu Card"), as the apps write
// it (kiff/tafs's pt, Android's values-pt) and as KIFF's pages and hold words
// do. The owner reads KIFF's words and the app's on one screen, so no pt line
// of KIFF's says "a Card", "da Card" or "uma Card".
func TestPortugueseCardIsMasculine(t *testing.T) {
	feminine := regexp.MustCompile(`\b(?i:a|da|na|pela|uma|sua|esta|essa|desta|nesta|dessa|nessa|nova) Card\b`)
	files, err := filepath.Glob("*pt.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no pt files: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range feminine.FindAllString(string(b), -1) {
			t.Errorf("%s: %q: Card is masculine in pt (\"o Card\", \"do Card\", \"um Card\")", f, m)
		}
	}
}

// A send handed to the person is sent from its own screen. The pt file
// addresses the person as "si", so "da sua vista" would read as the person's
// own view; the line names the send's ("do respetivo ecrã").
func TestPortugueseHandedSendNamesItsOwnScreen(t *testing.T) {
	got := Of(PT).Activity.HandedToYou("Permitida pelo seu Card")
	want := "Permitida pelo seu Card, e entregue a si: o envio espera que o envie a partir do respetivo ecrã, ou não"
	if got != want {
		t.Errorf("pt HandedToYou = %q, want %q", got, want)
	}
}

// A hand the person sent names the send's own screen too, as HandedToYou
// does: "da sua vista" read as "your" view beside "a si".
func TestPortugueseHandedSentNamesItsOwnScreen(t *testing.T) {
	got := Of(PT).Activity.HandedSent("Permitida pelo seu Card")
	want := "Permitida pelo seu Card, e entregue a si: enviou-a a partir do respetivo ecrã"
	if got != want {
		t.Errorf("pt HandedSent = %q, want %q", got, want)
	}
}

// A hand the person didn't send says nothing went out, as every other
// language does: "nothing left" reads as "nothing remained".
func TestEnglishHandedNotSentSaysNothingWentOut(t *testing.T) {
	got := Of(EN).Activity.HandedNotSent("Allowed by your Card")
	want := "Allowed by your Card, and handed to you: it wasn't sent, so nothing went out"
	if got != want {
		t.Errorf("en HandedNotSent = %q, want %q", got, want)
	}
}
