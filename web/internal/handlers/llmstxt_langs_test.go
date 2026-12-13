package handlers_test

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/content/llmstxt"
	"github.com/kiff/cloud/web/internal/pages"
)

// llms.txt's Languages line links KIFF's Privacy Policy in every language
// it's served in beyond /tafs's own eight (the line names those together,
// with two examples). It once left out 15 the site serves, Hindi, Catalan
// and Urdu among them.
func TestLLMsTxtNamesEveryLanguageThePrivacyPolicyIsIn(t *testing.T) {
	t.Parallel()
	body := llmstxt.Content()
	for _, lang := range pages.TranslatedLanguages() {
		if components.IsSiteLanguage(lang) {
			continue
		}
		if _, ok := pages.Translation(lang, "/privacy"); !ok {
			continue
		}
		url := "https://kiff.dev" + components.LangPath(lang, "/privacy")
		if !strings.Contains(body, url+",") && !strings.Contains(body, url+".") {
			t.Errorf("llms.txt doesn't link %s (%s)", url, lang)
		}
	}
}
