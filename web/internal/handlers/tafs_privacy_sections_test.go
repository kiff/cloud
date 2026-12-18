package handlers

import (
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/components"
)

// What KIFF keeps when you report an answer, and for how long (180 days), is
// said in §8, How long we keep it, in every language. A translation once
// carried it in another section's bullet (Language, Chrome, or what's sent to
// the AI), so a reader of §8 never saw it.
func TestTafsPrivacyReportedAnswersAreInRetention(t *testing.T) {
	t.Parallel()
	check := func(path, body string) {
		start := strings.Index(body, `<section id="retention">`)
		if start < 0 {
			t.Errorf("%s: no #retention section", path)
			return
		}
		sec := body[start : start+strings.Index(body[start:], "</section>")]
		if !strings.Contains(sec, "180") {
			t.Errorf("%s: §8 doesn't say how long a reported answer is kept", path)
		}
		// The page head names a 180x180 icon; the policy's own text says 180 once.
		if n := strings.Count(strings.ReplaceAll(body, "180x180", ""), "180"); n != 1 {
			t.Errorf("%s: the reported answer's period is said %d times, want once, in §8", path, n)
		}
	}
	check("/tafs/privacy", getPage(t, TafsPrivacy(), "/tafs/privacy").Body.String())
	for _, lang := range components.PageLanguages {
		if lang == "en" || !components.HasPage(lang, "/tafs/privacy") {
			continue
		}
		path := "/" + lang + "/tafs/privacy"
		check(path, getPage(t, Translated(lang, "/tafs/privacy", OfferLinks{}), path).Body.String())
	}
}
