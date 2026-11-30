package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// sitePage renders a public page in the site shell at path, as the site's
// own handlers do, with Cache-Control set to cache (none when empty).
func sitePage(path, cache string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cache != "" {
			w.Header().Set("Cache-Control", cache)
		}
		ctx := components.WithCanonicalPath(r.Context(), path)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page := components.LayoutSite("A page", "")
		_ = page.Render(templ.WithChildren(ctx, templ.NopComponent), w)
	})
}

func navManager(t *testing.T) *session.Manager {
	t.Helper()
	m, err := session.NewManager([]byte("a-test-secret-of-at-least-thirty-two-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// signedIn adds a valid session cookie from m to r.
func signedIn(t *testing.T, m *session.Manager, r *http.Request) {
	t.Helper()
	issue := httptest.NewRecorder()
	if err := m.Issue(issue, session.Session{Subject: "alice", Bearer: "b", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range issue.Result().Cookies() {
		r.AddCookie(c)
	}
}

func serveNav(h http.Handler, r *http.Request) (*httptest.ResponseRecorder, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec, rec.Body.String()
}

// Signed out, the nav offers Sign in, styled as a button, to /sign-in; signed
// in, the same spot reads Your account and goes to the dashboard.
func TestNavOffersSignInSignedOutAndYourAccountSignedIn(t *testing.T) {
	t.Parallel()
	m := navManager(t)
	h := handlers.MarkSignIn(m)(sitePage("/pricing", ""))

	rec, body := serveNav(h, httptest.NewRequest(http.MethodGet, "/pricing", nil))
	if want := `<a href="/sign-in" class="site-nav-signin" lang="en">Sign in</a>`; !strings.Contains(body, want) {
		t.Errorf("signed out: missing %q", want)
	}
	if strings.Contains(body, "Your account") {
		t.Error("signed out: the nav says Your account")
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "" {
		t.Errorf("signed out: Cache-Control %q, want it left to the page", cc)
	}

	r := httptest.NewRequest(http.MethodGet, "/pricing", nil)
	signedIn(t, m, r)
	rec, body = serveNav(h, r)
	if want := `<a href="/dashboard" class="site-nav-signin" lang="en">Your account</a>`; !strings.Contains(body, want) {
		t.Errorf("signed in: missing %q", want)
	}
	if strings.Contains(body, `href="/sign-in"`) {
		t.Error("signed in: the nav still offers Sign in")
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private" {
		t.Errorf("signed in: Cache-Control %q, want private", cc)
	}
}

// A signed-in page is never left for a shared cache: public and a bare
// max-age become private (keeping max-age), and a value already private or
// no-store stays.
func TestSignedInPageIsNeverPublic(t *testing.T) {
	t.Parallel()
	m := navManager(t)
	for cache, want := range map[string]string{
		"":                                 "private",
		"public, max-age=3600":             "private, max-age=3600",
		"max-age=60":                       "private, max-age=60",
		"public, max-age=60, s-maxage=600": "private, max-age=60",
		"no-store":                         "no-store",
		"private, max-age=60":              "private, max-age=60",
		"no-cache, no-store":               "no-cache, no-store",
	} {
		r := httptest.NewRequest(http.MethodGet, "/pricing", nil)
		signedIn(t, m, r)
		rec, _ := serveNav(handlers.MarkSignIn(m)(sitePage("/pricing", cache)), r)
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("page set %q: got %q, want %q", cache, got, want)
		}
	}
}

// A stale or forged cookie is signed out: the button offers Sign in.
func TestNavWithABadCookieOffersSignIn(t *testing.T) {
	t.Parallel()
	m := navManager(t)
	r := httptest.NewRequest(http.MethodGet, "/pricing", nil)
	signedIn(t, navManager(t), r) // a cookie from another secret
	r.Header.Set("Cookie", r.Header.Get("Cookie")+"x")
	_, body := serveNav(handlers.MarkSignIn(m)(sitePage("/pricing", "")), r)
	if !strings.Contains(body, `href="/sign-in" class="site-nav-signin"`) {
		t.Error("a bad cookie didn't read as signed out")
	}
}

// With sign-in not mounted, the nav offers no button that leads nowhere.
func TestNavWithoutSignInShowsNoButton(t *testing.T) {
	t.Parallel()
	_, body := serveNav(handlers.MarkSignIn(nil)(sitePage("/pricing", "")), httptest.NewRequest(http.MethodGet, "/pricing", nil))
	if strings.Contains(body, "site-nav-signin") {
		t.Error("a button is offered with sign-in off")
	}
}

// On a translated page the button speaks the page's language, marked as
// such inside the English nav.
func TestNavSignInSpeaksThePagesLanguage(t *testing.T) {
	t.Parallel()
	m := navManager(t)
	h := handlers.MarkSignIn(m)(sitePage("/fr/privacy", ""))
	_, body := serveNav(h, httptest.NewRequest(http.MethodGet, "/fr/privacy", nil))
	if want := `class="site-nav-signin" lang="fr">Se connecter</a>`; !strings.Contains(body, want) {
		t.Errorf("French page: missing %q", want)
	}
	r := httptest.NewRequest(http.MethodGet, "/fr/privacy", nil)
	signedIn(t, m, r)
	_, body = serveNav(h, r)
	if want := `class="site-nav-signin" lang="fr">Votre compte</a>`; !strings.Contains(body, want) {
		t.Errorf("French page, signed in: missing %q", want)
	}
}

// Static files never draw the nav: they pass with no sign-in state and keep
// their own caching, even for a signed-in browser.
func TestStaticFilesKeepTheirCaching(t *testing.T) {
	t.Parallel()
	m := navManager(t)
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if components.SignInStateFrom(r.Context()) != components.SignInOff {
			t.Error("a static file was given a sign-in state")
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.WriteHeader(http.StatusOK)
	})
	r := httptest.NewRequest(http.MethodGet, "/static/css/site.css", nil)
	signedIn(t, m, r)
	rec, _ := serveNav(handlers.MarkSignIn(m)(static), r)
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("static Cache-Control %q changed", got)
	}
}
