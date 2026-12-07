package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Dutch writes "het taf": a taf is neuter, as tafs's glossary has it (docs/languages.md, the Dutch
// row) and as tafs's own Dutch lines do. So no de-word article before a taf, with or without an
// adjective between them ("de taf", "de nieuwe taf", "elke taf", "dezelfde taf"); no -e adjective
// after an indefinite one ("een nieuwe taf", "elk andere taf"; "het nieuwe taf" is right); and no
// "die" as its relative pronoun ("taf die", "taf, die").
var (
	nlDeArticle = regexp.MustCompile(`(?i)\b(de|elke|iedere|deze|die|welke|dezelfde|diezelfde)\s+(?:([\p{L}-]+)\s+)?taf\b`)
	nlIndefAdj  = regexp.MustCompile(`(?i)\b(een|elk|ieder|geen|welk|enig)\s+(nieuwe|andere|enkele|eerste|volgende|vorige|actieve|gekoppelde)\s+taf\b`)
	nlRelative  = regexp.MustCompile(`(?i)\btaf,?\s+die\b`)
	// A possessive or "je" after "die" starts a new phrase ("wat die je taf geeft" isn't an article).
	nlNotAdjective = map[string]bool{"je": true, "jouw": true, "zijn": true, "haar": true, "hun": true, "ons": true, "onze": true, "uw": true, "mijn": true, "het": true, "een": true, "elk": true}
)

// nlTafAsDeWord returns each place text writes a taf as a de-word.
func nlTafAsDeWord(text string) []string {
	var found []string
	for _, m := range nlDeArticle.FindAllStringSubmatch(text, -1) {
		if m[2] != "" && nlNotAdjective[strings.ToLower(m[2])] {
			continue
		}
		found = append(found, m[0])
	}
	found = append(found, nlIndefAdj.FindAllString(text, -1)...)
	return append(found, nlRelative.FindAllString(text, -1)...)
}

func TestDutchTafCheckKnowsRightFromWrong(t *testing.T) {
	for _, wrong := range []string{
		"de taf", "De taf stopt", "elke taf", "iedere taf", "deze taf", "die taf", "welke taf",
		"dezelfde taf", "de nieuwe taf", "elke andere taf", "een nieuwe taf", "een andere taf",
		"elk nieuwe taf", "een enkele taf", "een taf die werkt", "het taf, die werkt",
	} {
		if len(nlTafAsDeWord(wrong)) == 0 {
			t.Errorf("%q passes, but writes a taf as a de-word", wrong)
		}
	}
	for _, right := range []string{
		"het taf", "Het taf stopt", "elk taf", "ieder taf", "dit taf", "dat taf", "welk taf",
		"hetzelfde taf", "het nieuwe taf", "het andere taf", "een nieuw taf", "een ander taf",
		"elk nieuw taf", "een taf dat werkt", "het taf, dat werkt", "wat die je taf geeft",
		"de tafs", "elke tafs-app",
	} {
		if got := nlTafAsDeWord(right); len(got) > 0 {
			t.Errorf("%q fails on %q, but is right", right, got)
		}
	}
}

func TestDutchWritesATafAsNeuter(t *testing.T) {
	var files []string
	for _, pattern := range []string{"nl_*.templ", "*_nl.go", "../../../api/internal/words/*nl.go"} {
		got, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, got...)
	}
	if len(files) < 10 {
		t.Fatalf("only %d Dutch files found: %v", len(files), files)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_templ.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range nlTafAsDeWord(string(raw)) {
			t.Errorf("%s: %q writes a taf as a de-word", f, m)
		}
	}
}
