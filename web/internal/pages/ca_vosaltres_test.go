package pages

import (
	"context"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

// The Catalan legal pages address the reader as vosaltres throughout, as most of each already did: no tu
// possessive or verb, in the pages or in the words they take from Go. The one exception is /ca/privacy's quote of the
// tafs app's AI consent ("ai-in-tafs"), which is the app's own words in the app's form of address, word for word
// (ai_consent_quote_test.go). The same goes for /ca/tafs/privacy's voice item, which quotes the app's voice consent
// (voiceWords("ca").Quote) word for word; the item's own lead and logs lines say vosaltres. The test renders the
// voice item too, so it checks those lines.
func TestCatalanLegalPagesSayVosaltres(t *testing.T) {
	saved := VoiceForCustomers
	defer func() { VoiceForCustomers = saved }()
	VoiceForCustomers = true
	tu := regexp.MustCompile(`(?i)\b(teu|teva|teus|teves|pots|hagis|escrius|envies|vincules|aprovis|actives|activis|inicies|toques|guardes|suprimeixis|desconnectes)\b`)
	for name, page := range map[string]templ.Component{
		"/ca/privacy": PrivacyCA(), "/ca/tafs/privacy": TafsPrivacyCA(), "/ca/terms": TermsCA(), "/ca/tafs/terms": TafsTermsCA(),
	} {
		var b strings.Builder
		if err := page.Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		html := b.String()
		if i := strings.Index(html, `id="ai-in-tafs"`); i >= 0 {
			if j := strings.Index(html[i:], "</ul>"); j >= 0 {
				html = html[:i] + html[i+j:]
			}
		}
		html = strings.Replace(html, escapeLikeTempl(voiceWords("ca").Quote), "", 1)
		if m := tu.FindAllString(html, -1); m != nil {
			t.Errorf("%s says tu: %v", name, m)
		}
		if !strings.Contains(html, "vostr") {
			t.Errorf("%s: no vosaltres at all", name)
		}
	}
}

// escapeLikeTempl escapes text as templ renders it, apostrophes included.
func escapeLikeTempl(s string) string { return html.EscapeString(s) }
