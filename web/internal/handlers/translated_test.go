package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/pages"
)

// getPage serves one request through the canonical-path middleware, as the
// binary wraps every route.
func getPage(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	CanonicalPath(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// A translated page is served at its language's path, marked as that
// language, with every language's URL in hreflang and in the row a
// reader changes language with. The browser's language changes nothing.
func TestATranslatedPageIsItsOwnURL(t *testing.T) {
	routes := TranslatedRoutes()
	if len(routes) == 0 {
		t.Skip("no translation is registered")
	}
	for _, tr := range routes {
		rec := getPage(t, Translated(tr.Lang, tr.Page, OfferLinks{}), tr.Path)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", tr.Path, rec.Code)
		}
		if got := rec.Header().Get("Content-Language"); got != components.LangTag(tr.Lang) {
			t.Errorf("%s: Content-Language %q", tr.Path, got)
		}
		for _, want := range []string{
			`<html lang="` + components.LangTag(tr.Lang) + `"`,
			`<link rel="canonical" href="` + components.SiteBaseURL + tr.Path + `"`,
			`<link rel="alternate" hreflang="en" href="` + components.SiteBaseURL + tr.Page + `"`,
			`<link rel="alternate" hreflang="x-default" href="` + components.SiteBaseURL + tr.Page + `"`,
			`<link rel="alternate" hreflang="` + components.LangTag(tr.Lang) + `" href="` + components.SiteBaseURL + tr.Path + `"`,
			`<nav class="lang-row"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %s", tr.Path, want)
			}
		}
		// /tafs draws its own header, footer and language stickers, in its language.
		if tr.Page == "/tafs" {
			for _, want := range []string{
				`aria-current="page"><b>` + strings.ToUpper(tr.Lang) + `</b>` + components.LanguageName(tr.Lang) + `<`,
				`href="/tafs" hreflang="en" lang="en"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("%s: missing %s", tr.Path, want)
				}
			}
			if strings.Contains(body, `<p class="translation-notice">`) {
				t.Errorf("%s: the product's page carries the legal notice", tr.Path)
			}
			continue
		}
		// A desk page draws /tafs's header and footer: its language row links
		// the same desk in English and marks its own language.
		if strings.HasPrefix(tr.Page, "/tafs/desks/") {
			for _, want := range []string{
				`href="` + tr.Page + `" hreflang="en" lang="en"`,
				`hreflang="` + tr.Lang + `" lang="` + tr.Lang + `" aria-current="page">` + strings.ToUpper(tr.Lang) + `<`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("%s: missing %s", tr.Path, want)
				}
			}
			if strings.Contains(body, `<p class="translation-notice">`) {
				t.Errorf("%s: a desk page carries the legal notice", tr.Path)
			}
			continue
		}
		for _, want := range []string{
			`aria-current="page">` + components.LanguageName(tr.Lang) + `<`,
			`href="` + tr.Page + `" lang="en" hreflang="en">English<`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %s", tr.Path, want)
			}
		}
		// The site's own navigation and footer speak the page's language where they have its words (a regional
		// variant reads its base's), and are marked with the language they do speak where they don't.
		chromeIn := tr.Lang
		if base, ok := components.VariantBase(chromeIn); ok {
			chromeIn = base
		}
		if !components.IsSiteLanguage(chromeIn) {
			chromeIn = "en"
		}
		header := `<header class="site-nav" role="banner">`
		if chromeIn != tr.Lang {
			header = `<header class="site-nav" role="banner" lang="` + components.LangTag(chromeIn) + `">`
		}
		if !strings.Contains(body, header) {
			t.Errorf("%s: missing %s", tr.Path, header)
		}
		// Legal text says the English version governs; where to get the app doesn't.
		if notice := strings.Contains(body, `<p class="translation-notice">`); notice == components.HasNoNotice(tr.Page) {
			t.Errorf("%s: translation notice shown = %v", tr.Path, notice)
		}
	}
}

// On a translated page the site's chrome is in the page's language: the skip
// link, the nav, the footer's tagline and columns. Its links go to the page's
// language where that page is translated, and to English, marked so, where it
// isn't. A language the chrome has no words for keeps it English.
func TestTheSiteChromeSpeaksThePagesLanguage(t *testing.T) {
	if len(TranslatedRoutes()) == 0 {
		t.Skip("no translation is registered")
	}
	de := getPage(t, Translated("de", "/privacy", OfferLinks{}), "/de/privacy").Body.String()
	for _, want := range []string{
		`<a class="skip-link" href="#main">Zum Inhalt springen</a>`,
		`aria-label="Navigationsmenü"`,
		`<nav class="site-primary-nav" aria-label="Hauptnavigation">`,
		`<a href="/de/tafs/pricing" class="site-nav-link">Preise</a>`,
		`<a href="/docs" class="site-nav-link" hreflang="en">Doku</a>`,
		`<a href="/delegate" class="site-nav-cta" hreflang="en">So funktioniert eine Card →</a>`,
		`<footer class="site-footer">`,
		`<p class="site-footer-tagline">Grenzen für KI-Agenten, von Menschen gesetzt.</p>`,
		`<nav class="site-footer-col" aria-label="Vertrauen"><span class="site-footer-col-title">Vertrauen</span>`,
		`<a href="/de/legal/dpa">AVV</a>`,
		`<a href="/de/support">Support</a>`,
		`<a href="/legal/sla" hreflang="en">SLA</a>`,
		`<a href="/docs/ai-act" hreflang="en">EU-KI-Verordnung</a>`,
	} {
		if !strings.Contains(de, want) {
			t.Errorf("/de/privacy: missing %s", want)
		}
	}
	if strings.Contains(de, "Skip to content") || strings.Contains(de, "Limits for AI agents") {
		t.Error("/de/privacy: the chrome still has English lines")
	}

	en := getPage(t, Cookies(), "/cookies").Body.String()
	for _, want := range []string{`Skip to content`, `<a href="/legal/dpa">DPA</a>`, `<a href="/docs" class="site-nav-link">docs</a>`} {
		if !strings.Contains(en, want) {
			t.Errorf("/cookies: missing %s", want)
		}
	}

	for _, tr := range TranslatedRoutes() {
		if tr.Lang != "ko" || tr.Page != "/privacy" {
			continue
		}
		ko := getPage(t, Translated(tr.Lang, tr.Page, OfferLinks{}), tr.Path).Body.String()
		for _, want := range []string{`<footer class="site-footer" lang="en">`, `<a href="/ko/privacy">Privacy</a>`, `<a href="/support">Support</a>`} {
			if !strings.Contains(ko, want) {
				t.Errorf("%s: missing %s", tr.Path, want)
			}
		}
	}
}

// The English page of a translated page lists its languages too, and an
// English-only page lists none.
func TestTheEnglishPageNamesItsLanguages(t *testing.T) {
	if len(TranslatedRoutes()) == 0 {
		t.Skip("no translation is registered")
	}
	body := getPage(t, Cookies(), "/cookies").Body.String()
	for _, want := range []string{`<html lang="en"`, `<nav class="lang-row"`, `hreflang="x-default" href="https://kiff.dev/cookies"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/cookies: missing %s", want)
		}
	}
	if strings.Contains(body, `class="translation-notice"`) || strings.Contains(body, `<header class="site-nav" role="banner" lang="en">`) {
		t.Errorf("/cookies: the English page is dressed as a translation")
	}
	sla := getPage(t, SLA(), "/legal/sla").Body.String()
	if strings.Contains(sla, "hreflang") || strings.Contains(sla, "lang-row") {
		t.Errorf("/legal/sla has no translations, and lists languages")
	}
}

// A page held back is not served in any other language, and its English
// page stops pointing at them: one switch, for counsel's answer.
func TestAHeldBackPageIsEnglishOnly(t *testing.T) {
	routes := TranslatedRoutes()
	if len(routes) == 0 {
		t.Skip("no translation is registered")
	}
	page := routes[0].Page
	pages.HeldBackTranslations[page] = true
	defer delete(pages.HeldBackTranslations, page)
	for _, tr := range TranslatedRoutes() {
		if tr.Page == page {
			t.Errorf("%s is still routed", tr.Path)
		}
	}
	rec := getPage(t, Translated(routes[0].Lang, page, OfferLinks{}), routes[0].Path)
	if rec.Code != http.StatusNotFound {
		t.Errorf("%s: status %d, want 404", routes[0].Path, rec.Code)
	}
	if alts := components.AlternatesOf(page); alts != nil {
		t.Errorf("%s still lists %d languages", page, len(alts))
	}
}

// The sitemap lists every translated URL, each with its page's languages.
func TestTheSitemapNamesEveryLanguage(t *testing.T) {
	routes := TranslatedRoutes()
	if len(routes) == 0 {
		t.Skip("no translation is registered")
	}
	body := getPage(t, Sitemap(), "/sitemap.xml").Body.String()
	if !strings.Contains(body, `xmlns:xhtml="http://www.w3.org/1999/xhtml"`) {
		t.Fatalf("the sitemap doesn't declare xhtml links")
	}
	for _, tr := range routes {
		if !strings.Contains(body, "<loc>"+components.SiteBaseURL+tr.Path+"</loc>") {
			t.Errorf("the sitemap lacks %s", tr.Path)
		}
		if !strings.Contains(body, `<xhtml:link rel="alternate" hreflang="`+components.LangTag(tr.Lang)+`" href="`+components.SiteBaseURL+tr.Path+`"></xhtml:link>`) {
			t.Errorf("the sitemap names no %s alternate for %s", tr.Lang, tr.Page)
		}
	}
	if !strings.Contains(body, `<xhtml:link rel="alternate" hreflang="x-default" href="`+components.SiteBaseURL+routes[0].Page+`"></xhtml:link>`) {
		t.Errorf("the sitemap names no default for %s", routes[0].Page)
	}
}

// The app host sends a translated page to kiff.dev, as it does the English one.
func TestATranslatedPathIsPublic(t *testing.T) {
	for path, want := range map[string]bool{"/de/privacy": true, "/pl/legal/dpa": true, "/ko/tafs/terms": true, "/ko/cookies": false, "/ja/privacy": true, "/ja/tafs": false, "/et/tafs/privacy": true, "/et/support": false, "/de/dashboard": false, "/xx/privacy": false, "/de": false, "/el/privacy": true, "/el/tafs/watch": false, "/lt/privacy": true, "/lt/legal/dpa": false, "/cs/privacy": true, "/cs/tafs": false, "/sk/privacy": true, "/sk/tafs/watch": false, "/sl/privacy": true, "/sl/legal/dpa": false, "/hu/privacy": true, "/hu/cookies": false, "/ro/privacy": true, "/ro/tafs": false, "/bg/privacy": true, "/bg/support": false, "/hr/privacy": true, "/hr/tafs/watch": false, "/tr/privacy": true, "/tr/support": false} {
		if got := isPublicPath(path); got != want {
			t.Errorf("isPublicPath(%q) = %v, want %v", path, got, want)
		}
	}
}
