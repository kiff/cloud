package pages

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

// partnerMarks is every partner badge /tafs may draw (its file under
// img/partners/) and the names its trademark notice must then carry: the mark
// and its owner, written the same in every language.
var partnerMarks = map[string][]string{
	"nvidia-inception":  {"NVIDIA Inception", "NVIDIA Corporation"},
	"elevenlabs-grants": {"ElevenLabs", "Eleven Labs Inc."},
}

var (
	partnerImg = regexp.MustCompile(`<img class="partner" src="[^"]*/img/partners/([a-z0-9-]+)\.[a-z]+`)
	noticeLine = regexp.MustCompile(`<p class="tm">([^<]*)</p>`)
)

// Each page carries a trademark notice for the marks it shows: a partner badge
// the notice doesn't name fails, in every language, and so does a badge this
// table doesn't know, until its names are added here and to the notice.
func TestTafsNoticeNamesEveryPartnerMarkItDraws(t *testing.T) {
	langs := append([]string{"en"}, languagesWith("/tafs")...)
	for _, lang := range langs {
		t.Run(lang, func(t *testing.T) {
			raw := renderPage(t, lang, "/tafs")
			var notice strings.Builder
			for _, m := range noticeLine.FindAllStringSubmatch(raw, -1) {
				notice.WriteString(html.UnescapeString(m[1]))
				notice.WriteString("\n")
			}
			drawn := partnerImg.FindAllStringSubmatch(raw, -1)
			if len(drawn) == 0 {
				t.Fatal("no partner badge found: the test reads nothing")
			}
			for _, m := range drawn {
				names, ok := partnerMarks[m[1]]
				if !ok {
					t.Errorf("the footer draws %q, which partnerMarks doesn't list: add its mark and owner here and to the notice", m[1])
					continue
				}
				for _, n := range names {
					if !strings.Contains(notice.String(), n) {
						t.Errorf("the footer draws %q, and the trademark notice doesn't name %q", m[1], n)
					}
				}
			}
		})
	}
}
