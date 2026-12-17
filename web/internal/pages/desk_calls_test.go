package pages

import (
	"os"
	"strings"
	"testing"
)

// The desk-calls paragraph stays off until the numbers are published, and is
// drawn once in /privacy's contact section in every language, inside its
// switch. Each language written says what's true of the desk line: an AI
// answers, AWS in the US keeps the call record 24 months, the assistant is
// AWS's own AI (Lex, Q in Connect, Bedrock) whose text AWS keeps 7 days,
// Amazon Transcribe, 30 days for the callback, and the keyed count. No
// Microsoft: the desk line's voice no longer goes through it. The switch
// can't turn on while a page's language has no words of its own.
func TestDeskCallsParagraph(t *testing.T) {
	pages, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range pages {
		page := e.Name()
		if !strings.HasSuffix(page, "privacy.templ") || strings.Contains(page, "tafs") {
			continue
		}
		lang := strings.TrimSuffix(strings.TrimSuffix(page, "privacy.templ"), "_")
		switch lang {
		case "":
			lang = "en"
		case "ptbr":
			lang = "pt-br"
		}
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		w := `<p id="desk-calls">{ deskCallsWords("` + lang + `") }</p>`
		if c := strings.Count(s, w); c != 1 {
			t.Errorf("%s: %d of %s, want 1", page, c, w)
			continue
		}
		n++
		at := strings.Index(s, w)
		if gate := strings.LastIndex(s[:at], "if DeskCallsShown {"); gate < 0 || strings.Contains(s[gate:at], "}\n") {
			t.Errorf("%s: the paragraph isn't inside if DeskCallsShown", page)
		}
		if contact := strings.Index(s, `<section id="contact">`); contact < 0 || at < contact {
			t.Errorf("%s: the paragraph isn't in the contact section", page)
		}
		if DeskCallsShown && deskCallsText[lang] == "" {
			t.Errorf("%s: shown, but %s has no words of its own", page, lang)
		}
	}
	if n != 49 {
		t.Errorf("drawn on %d /privacy pages, want 49", n)
	}
	for lang, text := range deskCallsText {
		for _, want := range []string{"KIFF", "Amazon Web Services", "24", "Amazon Lex", "Amazon Q in Connect", "Amazon Bedrock", "7", "Amazon Transcribe", "30"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: doesn't say %q", lang, want)
			}
		}
		if strings.Contains(text, "Microsoft") {
			t.Errorf("%s: still names Microsoft, which the desk line's voice no longer goes through", lang)
		}
	}
}
