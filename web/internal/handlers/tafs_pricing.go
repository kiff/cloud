package handlers

import (
	"net/http"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/pages"
)

// TafsPricing serves /tafs/pricing in English: what tafs costs. Its other
// languages are at /<lang>/tafs/pricing, with the translated pages.
func TafsPricing(o OfferLinks) http.Handler {
	build, _ := pages.Translation("en", "/tafs/pricing")
	return tafsApp(o, inEnglish(htmlPage(build(o))))
}

// PricingRedirects maps the old pricing page's paths to /tafs/pricing: /pricing
// to the English page, and /<lang>/pricing to that language's. A query the
// old page never read is dropped.
func PricingRedirects() map[string]string {
	out := map[string]string{"/pricing": "/tafs/pricing"}
	for _, lang := range components.SiteLanguages {
		if lang == "en" {
			continue
		}
		if _, ok := pages.Translation(lang, "/tafs/pricing"); ok {
			out["/"+lang+"/pricing"] = components.LangPath(lang, "/tafs/pricing")
		}
	}
	return out
}
