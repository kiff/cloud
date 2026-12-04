package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// hostManager is a session manager as production runs it: HTTPS, with the parent domain the signed-in hint is set for.
func hostManager(t *testing.T) *session.Manager {
	t.Helper()
	m, err := session.NewManager([]byte("a-test-secret-of-at-least-thirty-two-bytes"), session.WithSecure(true), session.WithDomain(".kiff.dev"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// issued are the cookies a sign-in sets, by name.
func issued(t *testing.T, m *session.Manager) map[string]*http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := m.Issue(rec, session.Session{Subject: "op_alice", Bearer: "b", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	out := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge >= 0 {
			out[c.Name] = c
		}
	}
	return out
}

// Only the parent domain's signed-in hint, or only an earlier deploy's domain-wide session cookie, reaches nothing
// signed in: the dashboard and the operator console, wired as cmd/web wires them, send it to sign-in and never run.
func TestNeitherTheHintNorTheOldCookieIsASession(t *testing.T) {
	t.Parallel()
	m := hostManager(t)
	got := issued(t, m)
	hint, sess := got[session.SignedInCookieName], got[session.HostCookieName]
	if hint == nil || sess == nil {
		t.Fatalf("sign-in set %v", got)
	}
	reached := false
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })
	dashboard := handlers.RequireSession(m)(inner)
	ops := handlers.RequireSession(m)(handlers.RequireOperator([]string{"op_alice"})(inner))
	for _, c := range []*http.Cookie{
		{Name: session.SignedInCookieName, Value: hint.Value},
		{Name: session.CookieName, Value: sess.Value}, // a valid session's value under the old, domain-wide name
	} {
		for path, h := range map[string]http.Handler{"/dashboard": dashboard, "/ops": ops} {
			reached = false
			r := httptest.NewRequest(http.MethodGet, "https://app.kiff.dev"+path, nil)
			r.AddCookie(c)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if reached || rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/sign-in?") {
				t.Errorf("%s with only %s: reached %v, %d %q; want sent to sign-in", path, c.Name, reached, rec.Code, rec.Header().Get("Location"))
			}
		}
	}
	// The session itself still reaches both.
	for path, h := range map[string]http.Handler{"/dashboard": dashboard, "/ops": ops} {
		reached = false
		r := httptest.NewRequest(http.MethodGet, "https://app.kiff.dev"+path, nil)
		r.AddCookie(&http.Cookie{Name: sess.Name, Value: sess.Value})
		h.ServeHTTP(httptest.NewRecorder(), r)
		if !reached {
			t.Errorf("%s with the session: not reached", path)
		}
	}
}

// On the site's other pages, the hint alone shows Your account; an earlier deploy's domain-wide session cookie shows
// Sign in, and the response clears it, with its Domain and host-only.
func TestNavReadsTheHintAndClearsTheOldCookie(t *testing.T) {
	t.Parallel()
	m := hostManager(t)
	got := issued(t, m)
	h := handlers.MarkSignIn(m)(sitePage("/pricing", ""))

	r := httptest.NewRequest(http.MethodGet, "https://kiff.dev/pricing", nil)
	r.AddCookie(&http.Cookie{Name: session.SignedInCookieName, Value: got[session.SignedInCookieName].Value})
	rec, body := serveNav(h, r)
	if !strings.Contains(body, "Your account") || rec.Header().Get("Cache-Control") != "private" {
		t.Errorf("hint only: Your account %v, Cache-Control %q", strings.Contains(body, "Your account"), rec.Header().Get("Cache-Control"))
	}

	r = httptest.NewRequest(http.MethodGet, "https://kiff.dev/pricing", nil)
	r.AddCookie(&http.Cookie{Name: session.CookieName, Value: got[session.HostCookieName].Value})
	rec, body = serveNav(h, r)
	if strings.Contains(body, "Your account") {
		t.Error("old cookie only: the nav says Your account")
	}
	var domain, hostOnly bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == session.CookieName && c.MaxAge < 0 {
			domain = domain || c.Domain == "kiff.dev"
			hostOnly = hostOnly || c.Domain == ""
		}
	}
	if !domain || !hostOnly {
		t.Errorf("old cookie only: cleared with Domain %v, host-only %v: %v", domain, hostOnly, rec.Result().Header["Set-Cookie"])
	}
}
