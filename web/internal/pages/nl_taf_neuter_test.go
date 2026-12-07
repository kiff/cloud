package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Dutch writes "het taf": a taf is neuter, as tafs's glossary has it (docs/languages.md, the Dutch
// row) and as tafs's own Dutch lines do. So no "de/elke/deze/welke/andere/nieuwe taf", and no
// "taf die" as its relative pronoun, on KIFF's Dutch pages or in its Dutch words.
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
	article := regexp.MustCompile(`(?i)\b(de|elke|deze|die|welke|andere|nieuwe)\s+taf\b`)
	relative := regexp.MustCompile(`(?i)\btaf\s+die\b`)
	for _, f := range files {
		if filepath.Ext(f) == ".go" && len(f) > 9 && f[len(f)-9:] == "_templ.go" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []*regexp.Regexp{article, relative} {
			for _, m := range re.FindAllIndex(raw, -1) {
				from, to := max(0, m[0]-40), min(len(raw), m[1]+40)
				t.Errorf("%s: %q writes a taf as a de-word: …%s…", f, raw[m[0]:m[1]], raw[from:to])
			}
		}
	}
}
