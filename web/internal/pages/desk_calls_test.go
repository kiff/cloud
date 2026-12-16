package pages

import (
	"os"
	"strings"
	"testing"
)

// The desk-calls paragraph stays off until the numbers are published, is drawn
// once on /privacy and /es/privacy inside its switch, and says what's true of
// the desk line in both: an AI answers, AWS in the US keeps the call record 24
// months, Microsoft gets what's said and never the number, no live recording,
// a voicemail deleted within a day, 30 days for the callback, and the keyed
// count for two days.
func TestDeskCallsParagraph(t *testing.T) {
	if DeskCallsShown {
		t.Fatal("desk_calls.json is shown before the desk numbers are published")
	}
	for page, lang := range map[string]string{"privacy.templ": "en", "es_privacy.templ": "es"} {
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		w := `<p id="desk-calls">{ deskCallsWords("` + lang + `") }</p>`
		if n := strings.Count(s, w); n != 1 {
			t.Fatalf("%s: %d of %s, want 1", page, n, w)
		}
		at := strings.Index(s, w)
		if gate := strings.LastIndex(s[:at], "if DeskCallsShown {"); gate < 0 || strings.Contains(s[gate:at], "}\n") {
			t.Errorf("%s: the paragraph isn't inside if DeskCallsShown", page)
		}
		text := deskCallsWords(lang)
		for _, want := range []string{"Colombia", "Ecuador", "Amazon Web Services", "24", "Microsoft", "Amazon Transcribe", "30", "hash"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: doesn't say %q", lang, want)
			}
		}
	}
}
