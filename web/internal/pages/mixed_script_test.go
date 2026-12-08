package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

// alphabets whose letters look like Latin ones: a Latin letter inside one of
// their words, or one of theirs inside a Latin word, reads the same on screen
// and is a different word to a search or a screen reader ("сè" with a Latin
// è, "paroolivälјad" with a Cyrillic ј).
var lookalikeAlphabets = []*unicode.RangeTable{unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Georgian}

func lookalike(r rune) bool {
	for _, t := range lookalikeAlphabets {
		if unicode.Is(t, r) {
			return true
		}
	}
	return false
}

// mixedWord reports a word that mixes Latin letters with one of the lookalike
// alphabets. The one mix allowed is a brand written in ASCII followed by the
// language's own ending ("tafови", "tafын").
func mixedWord(w string) bool {
	seenOther, latinAfter := false, false
	for _, r := range w {
		switch {
		case lookalike(r):
			seenOther = true
		case unicode.Is(unicode.Latin, r):
			if seenOther || r > unicode.MaxASCII {
				latinAfter = true
			}
		}
	}
	if !seenOther {
		return false
	}
	return latinAfter
}

func mixedWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) }) {
		if mixedWord(w) {
			out = append(out, w)
		}
	}
	return out
}

func TestMixedWordCatchesLookalikes(t *testing.T) {
	for w, want := range map[string]bool{
		"сè": true, "сѐ": false, "paroolivälјad": true, "paroolivõljad": false,
		"tafови": false, "tafын": false, "Сè": true, "KIFF": false, "παράδειγμα": false,
	} {
		if got := mixedWord(w); got != want {
			t.Errorf("mixedWord(%q) = %v, want %v", w, got, want)
		}
	}
}

// No word in the site's pages or words mixes Latin letters with Cyrillic,
// Greek, Armenian or Georgian ones, beyond a brand with its ending.
func TestNoWordMixesLookalikeAlphabets(t *testing.T) {
	for _, dir := range []string{".", "../words"} {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || strings.HasSuffix(name, "_test.go") || !(strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".templ")) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(b), "\n") {
				if ws := mixedWords(line); len(ws) > 0 {
					t.Errorf("%s:%d: %q mixes Latin with a lookalike alphabet", filepath.Join(dir, name), i+1, ws)
				}
			}
		}
	}
}
