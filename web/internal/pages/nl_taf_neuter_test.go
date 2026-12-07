package pages

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Dutch writes "het taf": a taf is neuter, as tafs's glossary and tafs's own Dutch lines have it.
// So no de-word article before a taf, with or without an adjective between them ("de taf",
// "de nieuwe taf", "elke taf", "dezelfde taf"); no -e adjective after an indefinite one
// ("een nieuwe taf", "elk andere taf"; "het nieuwe taf" is right); and no "die" as its relative
// pronoun ("taf die", "taf, die").
var (
	nlDeArticle = regexp.MustCompile(`(?i)\b(de|elke|iedere|deze|die|welke|dezelfde|diezelfde)\s+(?:([\p{L}-]+)\s+)?taf\b`)
	nlIndefAdj  = regexp.MustCompile(`(?i)\b(een|elk|ieder|geen|welk|enig)\s+(nieuwe|andere|enkele|eerste|volgende|vorige|actieve|gekoppelde)\s+taf\b`)
	nlRelative  = regexp.MustCompile(`(?i)\btaf,?\s+die\b`)
	// A possessive or "je" after "die" starts a new phrase ("wat die je taf geeft" isn't an article).
	nlNotAdjective = map[string]bool{"je": true, "jouw": true, "zijn": true, "haar": true, "hun": true, "ons": true, "onze": true, "uw": true, "mijn": true, "het": true, "een": true, "elk": true, "geen": true}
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
		"de tafs", "elke tafs-app", "Stappen die geen taf noemen",
	} {
		if got := nlTafAsDeWord(right); len(got) > 0 {
			t.Errorf("%q fails on %q, but is right", right, got)
		}
	}
}

// nlValues returns the Dutch text in a file that keeps every language together: each string after
// an "nl" key, whether the key holds one string or a struct, list or map of them.
func nlValues(src string) []string {
	var out []string
	key := regexp.MustCompile(`"nl(?:-NL)?"\s*:\s*`)
	for _, at := range key.FindAllStringIndex(src, -1) {
		i := at[1]
		if i >= len(src) {
			continue
		}
		switch src[i] {
		case '"', '`':
			if s, end := goString(src, i); end > i {
				out = append(out, s)
			}
		case '{', '[':
			depth := 0
			for j := i; j < len(src); j++ {
				switch c := src[j]; c {
				case '"', '`':
					s, end := goString(src, j)
					if !strings.HasPrefix(strings.TrimLeft(src[end+1:], " \t"), ":") {
						out = append(out, s) // a key ("a": …) isn't text
					}
					j = end
				case '{', '[', '(':
					depth++
				case '}', ']', ')':
					depth--
				}
				if depth == 0 {
					break
				}
			}
		}
	}
	return out
}

// goString reads the string literal that starts at src[i] and returns it with the index of its
// closing quote.
func goString(src string, i int) (string, int) {
	q := src[i]
	for j := i + 1; j < len(src); j++ {
		if q == '"' && src[j] == '\\' {
			j++
			continue
		}
		if src[j] == q {
			return src[i+1 : j], j
		}
	}
	return "", i
}

func TestDutchTextInEveryLanguageFileIsFound(t *testing.T) {
	src := "var m = map[string]T{\n\t\"de\": {\"der taf\"},\n\t\"nl\": {\"Elke taf\", `de taf`, \"een \\\"x\\\" taf\"},\n\t\"fr\": {\"de chaque taf\"},\n}\nvar n = map[string]string{\"nl\": \"bij de taf\", \"es\": \"de cada taf\"}"
	got := nlValues(src)
	want := []string{"Elke taf", "de taf", `een \"x\" taf`, "bij de taf"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("nlValues found %q, want %q", got, want)
	}
	if json := nlValues(`{"en": {"a": "the taf"}, "nl": {"a": "naar de taf", "b": "x"}}`); strings.Join(json, "|") != "naar de taf|x" {
		t.Fatalf("nlValues found %q in JSON", json)
	}
}

func TestDutchWritesATafAsNeuter(t *testing.T) {
	// Consent A v3's body is quoted word for word as the owner signed it, "de taf" and all, so it
	// isn't checked here; its next version takes "het taf".
	signed := voiceText["nl"].Quote
	if !strings.Contains(signed, "taf") {
		t.Fatalf("the Dutch consent A v3 body isn't where this test looks: %q", signed)
	}
	dutchOnly := regexp.MustCompile(`^(nl_.*\.templ|.*_nl\.go|(cards_)?nl\.go)$`)
	checked := 0
	for _, root := range []string{"..", "../../../api/internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				if d != nil && d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return err
			}
			name := d.Name()
			if strings.HasSuffix(name, "_templ.go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var texts []string
			switch {
			case dutchOnly.MatchString(name):
				texts = []string{string(raw)}
			case strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".json"):
				texts = nlValues(string(raw))
			}
			if len(texts) > 0 {
				checked++
			}
			for _, text := range texts {
				for _, m := range nlTafAsDeWord(strings.ReplaceAll(text, signed, "")) {
					t.Errorf("%s: %q writes a taf as a de-word", path, m)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 40 {
		t.Fatalf("only %d files with Dutch checked", checked)
	}
}
