package pages

import (
	"strings"
	"testing"
)

// The pricing ring says what lasts in the pricing page's own words: a pack does, and a month's credits don't.
func TestThePricingRingSaysWhatThePricingPageSays(t *testing.T) {
	for _, w := range []tafsWords{tafsEN, tafsDE, tafsES, tafsFR, tafsIT, tafsNL, tafsPL, tafsPT} {
		lasts, _, _ := strings.Cut(w.Price.Ring, " · ")
		if body := tafsPricingByLang[w.lang()].PacksBody; lasts == "" || !strings.Contains(strings.ToLower(body), strings.ToLower(lasts)) {
			t.Errorf("%s: the ring says %q, and the pricing page %q", w.lang(), lasts, body)
		}
	}
}
