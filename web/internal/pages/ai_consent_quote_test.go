package pages

import (
	"encoding/json"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Each /<lang>/privacy page says the tafs app asks "in these words" and quotes the app's AI consent in its
// "ai-in-tafs" list: lines 1 and 2 joined, then lines 3 to 7, word for word. The app's lines are what people
// agree to, so when they differ the page is corrected to the app's, never the reverse. testdata/ai_consent_lines.json
// pins the app's lines from kiff/tafs; scripts/ai_consent_lines.py makes it again.

// The page file of each app language, where it isn't <lang>_privacy.templ.
var consentPage = map[string]string{"en": "privacy.templ", "pt-BR": "ptbr_privacy.templ", "sr-Latn": "sr_privacy.templ", "zh-Hant": "zh_privacy.templ"}

// App languages that show another language's consent lines.
var consentFallback = map[string]string{"pt-BR": "pt"}

// Languages written without a space between sentences.
var consentNoSpace = map[string]bool{"ja": true, "zh-Hant": true}

func consentQuote(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, `id="ai-in-tafs"`)
	if i < 0 {
		t.Fatalf("%s: no ai-in-tafs section", file)
	}
	j := strings.Index(s[i:], "</ul>")
	if j < 0 {
		t.Fatalf("%s: ai-in-tafs has no list", file)
	}
	tag := regexp.MustCompile(`<[^>]+>`)
	var out []string
	for _, m := range regexp.MustCompile(`(?s)<li>(.*?)</li>`).FindAllStringSubmatch(s[i:i+j], -1) {
		out = append(out, strings.TrimSpace(html.UnescapeString(tag.ReplaceAllString(m[1], ""))))
	}
	return out
}

func TestPrivacyPagesQuoteTheAppsConsent(t *testing.T) {
	b, err := os.ReadFile("testdata/ai_consent_lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var pin struct {
		Lines map[string][]string `json:"lines"`
	}
	if err := json.Unmarshal(b, &pin); err != nil {
		t.Fatal(err)
	}
	if len(pin.Lines["en"]) != 7 {
		t.Fatalf("the pin has no English consent lines")
	}
	langs := map[string]bool{}
	for l := range pin.Lines {
		langs[l] = true
	}
	for l := range consentFallback {
		langs[l] = true
	}
	for l := range langs {
		lines := pin.Lines[l]
		if lines == nil {
			lines = pin.Lines[consentFallback[l]]
		}
		file := consentPage[l]
		if file == "" {
			file = l + "_privacy.templ"
		}
		join := " "
		if consentNoSpace[l] {
			join = ""
		}
		want := append([]string{lines[0] + join + lines[1]}, lines[2:]...)
		got := consentQuote(t, file)
		if len(got) != len(want) {
			t.Errorf("%s (%s): %d quoted lines, the app has %d", file, l, len(got), len(want))
			continue
		}
		for k := range want {
			if got[k] != want[k] {
				t.Errorf("%s (%s), bullet %d:\n page: %s\n  app: %s", file, l, k+1, got[k], want[k])
			}
		}
	}
}
