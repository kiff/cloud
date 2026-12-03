package handlers

import (
	"net/http"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/pages"
)

// PricingLinks carries the operator-configured paid-activation
// URLs the pricing page renders as CTAs. Empty values are valid
// and cause the page to fall back to the founder-led mailto: CTAs;
// non-empty values are rendered verbatim as the href on the
// corresponding tier card.
//
// The fields are URLs, not opaque tokens — typically Stripe
// Payment Links, Lemon Squeezy checkouts, or any other hosted
// checkout that survives a `<a href="...">` round-trip. The cloud
// does not interpret them. KIFF never touches card data; whichever
// processor sits behind the link is the system of record for
// payment.
//
// The operator's paid-activation runbook has the
// procedure that turns a payment back into a paid plan
// activation.
type PricingLinks struct {
	// Offer is the app's links, shared with /tafs.
	Offer                  OfferLinks
	LaunchPilotCheckoutURL string
	TeamCheckoutURL        string
	BusinessIntakeURL      string
}

// Pricing serves the public pricing-lite page at /pricing.
//
// The page is the offer in credits: Solo and Company, committed volume, and
// what counts. There is no free plan and no trial. BusinessIntakeURL
// supplies the Company plan's booking link; otherwise it falls back to
// Gabriel's email. The legacy checkout URLs are not rendered.
func Pricing(links PricingLinks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pages.Pricing(links.view()).Render(r.Context(), w)
	})
}

// PricingLang serves the pricing page in lang at /<lang>/pricing. It isn't
// one of the translated pages every language has (components.TranslatedPages):
// it's written in the site languages alone, so the page says its language on
// <html lang> and Content-Language, and links elsewhere stay as they are.
func PricingLang(lang string, links PricingLinks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, ok := pages.PricingInLang(lang, links.view())
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Language", components.LangTag(lang))
		_ = page.Render(components.WithHTMLLanguage(r.Context(), lang), w)
	})
}

func (links PricingLinks) view() pages.PricingView {
	return pages.PricingView{
		Offer:                  links.Offer,
		LaunchPilotCheckoutURL: links.LaunchPilotCheckoutURL,
		TeamCheckoutURL:        links.TeamCheckoutURL,
		BusinessIntakeURL:      links.BusinessIntakeURL,
	}
}
