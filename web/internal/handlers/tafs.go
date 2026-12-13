package handlers

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/pages"
)

// OfferLinks are the app's links, for /tafs, /tafs/download and /tafs/pricing.
type OfferLinks = pages.OfferLinks

// Tafs serves /tafs: tafs, the KIFF family's product for business owners.
func Tafs(o OfferLinks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		dataRead(w)
		now := o
		now.AppStoreLive = pages.IPhoneLive(o.AppStoreLive)
		ctx := withTafsApp(r.Context(), "en", now.PlayURL, now.AppStoreLive)
		_ = pages.Tafs(now).Render(components.WithPageJSONLD(ctx, pages.TafsAskJSONLD("en")), w)
	})
}

// withTafsApp gives a page the tafs app's structured data in its head
// (pages.TafsAppJSONLD): /tafs, /tafs/download and /tafs/pricing.
func withTafsApp(ctx context.Context, lang, playURL string, appStoreLive bool) context.Context {
	return components.WithPageJSONLD(ctx, pages.TafsAppJSONLD(lang, playURL, appStoreLive))
}

// tafsApp is h with the tafs app's structured data in its head.
func tafsApp(o OfferLinks, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(withTafsApp(r.Context(), "en", o.PlayURL, pages.IPhoneLive(o.AppStoreLive))))
	})
}

// TafsDesk serves /tafs/desks/<desk>: one desk KIFF runs on tafs, in
// English (the other languages are at /<lang>/tafs/desks/<desk>).
func TafsDesk(slug string) http.Handler { return inEnglish(htmlPage(pages.TafsDeskEN(slug))) }

// TafsWatch serves /tafs/watch: tafs on a watch, in English (the other
// languages are at /<lang>/tafs/watch).
func TafsWatch() http.Handler { return htmlPage(pages.TafsWatch()) }

// TafsPrivacy serves /tafs/privacy: tafs's own privacy policy, in English
// (the other languages are at /<lang>/tafs/privacy),
// with the Google user data section Google's review of the sign-in reads.
func TafsPrivacy() http.Handler { return inEnglish(htmlPage(pages.TafsPrivacy())) }

// TafsTerms serves /tafs/terms: tafs's terms, in English (the other
// languages are at /<lang>/tafs/terms), restating KIFF's.
func TafsTerms() http.Handler { return inEnglish(htmlPage(pages.TafsTerms())) }

// inEnglish marks a page's response as English: Content-Language: en, to
// match its <html lang="en">.
func inEnglish(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Language", "en")
		h.ServeHTTP(w, r)
	})
}

// htmlPage serves a page that needs nothing from the request.
func htmlPage(c templ.Component) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = c.Render(r.Context(), w)
	})
}
