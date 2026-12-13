package pages

import (
	"strings"
	"testing"
)

// refundAddress is where a person who paid KIFF directly asks to withdraw or
// for a refund: support reads it and refunds in Stripe.
const refundAddress = "support@kiff.dev"

// TestTermsSayWhereToAskForARefund: in every language, KIFF's Terms §8 and
// tafs's Terms say where to write to withdraw or ask for a refund, so "on
// request" names a place. KIFF's Terms carry it in their fees section (they
// also give the address in §17, for leaving), and tafs's Terms in the
// paragraph that points to that section.
func TestTermsSayWhereToAskForARefund(t *testing.T) {
	langs := []string{"en"}
	for lang := range translations {
		langs = append(langs, lang)
	}
	if len(langs) < 49 {
		t.Fatalf("got %d languages, want at least 49", len(langs))
	}
	mailto := `href="mailto:` + refundAddress + `"`
	for _, lang := range langs {
		kiff := renderPage(t, lang, "/terms")
		start := strings.Index(kiff, `id="fees"`)
		if start < 0 {
			t.Fatalf("%s /terms: no fees section", lang)
		}
		fees := kiff[start:]
		if end := strings.Index(fees, "</section>"); end >= 0 {
			fees = fees[:end]
		}
		if !strings.Contains(fees, mailto) {
			t.Errorf("%s /terms: §8 doesn't say where to ask for a refund", lang)
		}

		tafs := renderPage(t, lang, "/tafs/terms")
		link := strings.Index(tafs, `terms#fees"`)
		if link < 0 {
			t.Fatalf("%s /tafs/terms: no link to KIFF's §8", lang)
		}
		para := tafs[strings.LastIndex(tafs[:link], "<p>"):link]
		if !strings.Contains(para, mailto) {
			t.Errorf("%s /tafs/terms: the refund paragraph doesn't say where to ask", lang)
		}
	}
}

// TestTafsPricingSaysWhereToAskForARefund: the pricing page's refund answer
// names the same address in each of its languages.
func TestTafsPricingSaysWhereToAskForARefund(t *testing.T) {
	for lang, w := range tafsPricingByLang {
		if !strings.Contains(w.ARefund, refundAddress) {
			t.Errorf("%s /tafs/pricing: the refund answer doesn't say where to ask", lang)
		}
	}
}
