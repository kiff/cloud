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
