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
// So no de-word article before a taf, with or without adjectives between them ("de taf",
// "de nieuwe taf", "elke taf", "dezelfde taf", "de goed werkende taf", "de door Coach gemaakte taf");
// no -e adjective after an indefinite one ("een nieuwe taf", "één slimme taf", "een eigen nieuwe taf";
// "het nieuwe taf" and "een nieuw taf" are right); and no "die" as its relative pronoun ("taf die",
// "taf, die", nor "welke"). An ordinal or superlative ("een tweede taf", "een laatste taf") and an adjective that
// never changes ("een oranje taf") keep their -e, so they're right after "een" too.
// The text is read as a reader sees it: markup out, and a no-break space is a space.
var (
	nlToken    = regexp.MustCompile(`(?i)zo['’]n\b|[\p{L}\p{N}-]+|[^\s\p{L}\p{N}-]`)
	nlWord     = regexp.MustCompile(`^[\p{L}\p{N}-]+$`)
	nlTag      = regexp.MustCompile(`<[^<>]*>`)
	nlSpace    = strings.NewReplacer("&nbsp;", " ", "&#160;", " ", "\u00a0", " ", "\u202f", " ", "\u2007", " ")
	nlRelative = regexp.MustCompile(`(?i)\btaf,?\s+(?:die|welke)\b`)
	nlDeWords  = map[string]bool{"de": true, "elke": true, "iedere": true, "deze": true, "die": true, "welke": true, "dezelfde": true, "diezelfde": true}
	nlIndef    = map[string]bool{"een": true, "één": true, "elk": true, "ieder": true, "geen": true, "welk": true, "enig": true, "zo'n": true, "zo’n": true}
	// A possessive or "je" after "die" starts a new phrase ("wat die je taf geeft" isn't an article).
	nlNotAdjective = map[string]bool{"je": true, "jouw": true, "zijn": true, "haar": true, "hun": true, "ons": true, "onze": true, "uw": true, "mijn": true, "het": true, "een": true, "elk": true, "geen": true}
	// Words that end a noun phrase, so a taf after them isn't the article's ("de app en je taf").
	nlBreak = map[string]bool{"en": true, "of": true, "maar": true, "want": true, "dan": true, "van": true, "voor": true, "met": true, "naar": true, "bij": true, "in": true, "op": true, "aan": true, "om": true, "uit": true, "tot": true, "over": true, "dat": true, "dit": true, "wat": true, "wie": true, "waar": true, "is": true, "zijn": true}
	// -e words that are right with "een": ordinals, superlatives and adjectives that never change.
	nlKeepsE = map[string]bool{"tweede": true, "derde": true, "vierde": true, "vijfde": true, "zesde": true, "zevende": true, "negende": true, "tiende": true, "elfde": true, "twaalfde": true, "oranje": true, "roze": true, "beige": true, "mauve": true, "crème": true}
)

func nlKeepsItsE(word string) bool { return nlKeepsE[word] || strings.HasSuffix(word, "ste") }

// nlTafAsDeWord returns each place text writes a taf as a de-word.
func nlTafAsDeWord(text string) []string {
	text = nlSpace.Replace(nlTag.ReplaceAllString(text, ""))
	tokens := nlToken.FindAllString(text, -1)
	var found []string
	for i, tok := range tokens {
		article := strings.ToLower(tok)
		de, indef := nlDeWords[article], nlIndef[article]
		if !de && !indef {
			continue
		}
		// The taf this word goes with: within three words, none of them punctuation or a phrase's end.
		for j := i + 1; j < len(tokens) && j <= i+4; j++ {
			word := strings.ToLower(tokens[j])
			if word == "taf" {
				between := make([]string, 0, j-i-1)
				for _, w := range tokens[i+1 : j] {
					between = append(between, strings.ToLower(w))
				}
				if nlWrongBefore(de, between) {
					found = append(found, strings.Join(tokens[i:j+1], " "))
				}
				break
			}
			if !nlWord.MatchString(word) || nlBreak[word] || (j > i+1 && nlNotAdjective[word]) {
				break
			}
		}
	}
	return append(found, nlRelative.FindAllString(text, -1)...)
}

// nlWrongBefore says whether an article (a de-word, or an indefinite one) and the words between it and
// "taf" write the taf as a de-word.
func nlWrongBefore(de bool, between []string) bool {
	last := ""
	if len(between) > 0 {
		last = between[len(between)-1]
	}
	if de {
		switch {
		case len(between) == 0:
			return true
		case len(between) == 1:
			return !nlNotAdjective[last]
		default:
			return !nlNotAdjective[between[0]] && strings.HasSuffix(last, "e")
		}
	}
	return len(between) > 0 && strings.HasSuffix(last, "e") && !nlKeepsItsE(last) && !nlNotAdjective[between[0]]
}

func TestDutchTafCheckKnowsRightFromWrong(t *testing.T) {
	for _, wrong := range []string{
		"de taf", "De taf stopt", "elke taf", "iedere taf", "deze taf", "die taf", "welke taf",
		"dezelfde taf", "de nieuwe taf", "elke andere taf", "een nieuwe taf", "een andere taf",
		"elk nieuwe taf", "een enkele taf", "een taf die werkt", "het taf, die werkt",
		// Cases the first check let through: an adjective, markup or a no-break space after the article.
		"één nieuwe taf", "een slimme taf", "een kleine taf", "een eigen nieuwe taf", "de goed werkende taf",
		"de <strong>taf</strong>", "de\u00a0taf", "de&nbsp;taf", "een actieve gekoppelde taf", "de door Coach gemaakte taf",
		"geen enkele taf", "Elke andere taf", "zo'n nieuwe taf", "Zo’n nieuwe taf", "een taf welke werkt",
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
		"een tweede taf", "een laatste taf", "een oranje taf", "één taf", "een eigen taf", "geen enkel taf",
		"de app en je taf", "de stap voor elk taf", "de <strong>tafs</strong>", "je nieuwe taf", "wat die je nieuwe taf geeft",
		"zo'n nieuw taf", "zo’n taf", "een taf waarvan je de naam kent",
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
