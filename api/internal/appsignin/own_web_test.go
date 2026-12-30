package appsignin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A KIFF sends a sign-in back to its own tafs on the web alone, never to another KIFF's: neither to begin it, nor with a refusal.
func TestASignInGoesBackToItsOwnTafsOnTheWeb(t *testing.T) {
	const own = "https://web.test.example"
	for _, c := range []struct {
		h         *Handler
		its, isnt string
	}{{New(true, "https://app.example/sign-in/app"), WebRedirectURI, own + "/"}, {New(true, "https://app.example/sign-in/app", WithTafsWeb(own)), own + "/", WebRedirectURI}} {
		ask := func(redirect string) *httptest.ResponseRecorder {
			w := httptest.NewRecorder()
			c.h.Authorize(w, httptest.NewRequest(http.MethodGet, "/oauth/authorize?client_id="+ClientID+"&redirect_uri="+url.QueryEscape(redirect), nil))
			return w
		}
		// With nothing else said, its own hears why; another's is refused where it stands.
		if w := ask(c.its); w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), c.its+"?") {
			t.Errorf("its own %s: %d %s", c.its, w.Code, w.Header().Get("Location"))
		}
		if w := ask(c.isnt); w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
			t.Errorf("another's %s: %d %s", c.isnt, w.Code, w.Header().Get("Location"))
		}
		if got := c.h.errorRedirect(c.isnt, "", "x", "y"); !strings.HasPrefix(got, RedirectURI) {
			t.Errorf("a refusal goes to another's page: %s", got)
		}
		if c.h.WebRedirect() != c.its {
			t.Errorf("%s, not %s", c.h.WebRedirect(), c.its)
		}
	}
}
