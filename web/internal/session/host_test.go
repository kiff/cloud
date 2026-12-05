package session_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/session"
)

func newSecureManager(t *testing.T, opts ...session.ManagerOption) *session.Manager {
	t.Helper()
	m, err := session.NewManager([]byte(testSecretA), append([]session.ManagerOption{session.WithSecure(true)}, opts...)...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m
}

func aliceFor(d time.Duration) session.Session {
	return session.Session{Subject: "user_alice", Bearer: "stub-user_alice", ExpiresAt: time.Now().UTC().Add(d)}
}

func cookiesByName(rec *httptest.ResponseRecorder) map[string][]*http.Cookie {
	out := map[string][]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		out[c.Name] = append(out[c.Name], c)
	}
	return out
}

// Over HTTPS the session cookie is __Host-: Secure, Path=/, no Domain, so only the host that set it ever gets it, a
// parent domain configured or not.
func TestIssue_OverHTTPSTheSessionIsHostOnly(t *testing.T) {
	t.Parallel()
	for _, opts := range [][]session.ManagerOption{nil, {session.WithDomain(".kiff.dev")}} {
		m := newSecureManager(t, opts...)
		rec := httptest.NewRecorder()
		if err := m.Issue(rec, aliceFor(time.Hour)); err != nil {
			t.Fatalf("Issue: %v", err)
		}
		got := cookiesByName(rec)[session.HostCookieName]
		if len(got) != 1 {
			t.Fatalf("Set-Cookie: %v, want one %s", rec.Result().Header["Set-Cookie"], session.HostCookieName)
		}
		c := got[0]
		if !c.Secure || c.Path != "/" || c.Domain != "" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: Secure=%v Path=%q Domain=%q HttpOnly=%v SameSite=%v, want Secure, /, no Domain, HttpOnly, Lax", c.Name, c.Secure, c.Path, c.Domain, c.HttpOnly, c.SameSite)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Domain != "" && c.Name != session.SignedInCookieName && c.MaxAge >= 0 {
				t.Errorf("%s is set for %q: only the signed-in hint may be", c.Name, c.Domain)
			}
		}
	}
}

// Over plain HTTP (local dev) the session cookie keeps its plain name, and is host-only too.
func TestIssue_OverHTTPTheSessionIsHostOnly(t *testing.T) {
	t.Parallel()
	m, err := session.NewManager([]byte(testSecretA), session.WithDomain(".kiff.dev"))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := m.Issue(rec, aliceFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got := cookiesByName(rec)[session.CookieName]
	if len(got) != 1 || got[0].Domain != "" {
		t.Fatalf("Set-Cookie: %v, want one host-only %s", rec.Result().Header["Set-Cookie"], session.CookieName)
	}
}

// The signed-in hint for the parent domain says until when, and nothing about who: no subject, no bearer.
func TestIssue_TheSignedInHintCarriesNoOne(t *testing.T) {
	t.Parallel()
	m := newSecureManager(t, session.WithDomain(".kiff.dev"))
	s := aliceFor(time.Hour)
	s.Email, s.SessionID = "alice@example.com", "sess_alice"
	rec := httptest.NewRecorder()
	if err := m.Issue(rec, s); err != nil {
		t.Fatal(err)
	}
	hint := cookiesByName(rec)[session.SignedInCookieName]
	if len(hint) != 1 || hint[0].Domain != "kiff.dev" || !hint[0].Secure || !hint[0].HttpOnly {
		t.Fatalf("Set-Cookie: %v, want one Secure HttpOnly %s for kiff.dev", rec.Result().Header["Set-Cookie"], session.SignedInCookieName)
	}
	raw := hint[0].Value
	for _, who := range []string{"user_alice", "stub-user_alice", "alice@example.com", "sess_alice"} {
		if strings.Contains(raw, who) || strings.Contains(decodePayload(t, raw), who) {
			t.Errorf("the hint carries %q", who)
		}
	}
	// Without a parent domain there's no hint.
	rec = httptest.NewRecorder()
	if err := newSecureManager(t).Issue(rec, s); err != nil {
		t.Fatal(err)
	}
	if len(cookiesByName(rec)[session.SignedInCookieName]) != 0 {
		t.Errorf("a hint without a parent domain: %v", rec.Result().Header["Set-Cookie"])
	}
}

// A request with only the hint has no session: Read refuses it, though the nav may say signed in until it expires.
func TestRead_TheHintAloneIsNoSession(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	m, err := session.NewManager([]byte(testSecretA), session.WithSecure(true), session.WithDomain(".kiff.dev"), session.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := m.Issue(rec, session.Session{Subject: "user_alice", Bearer: "b", ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	hint := cookiesByName(rec)[session.SignedInCookieName][0]
	r := httptest.NewRequest(http.MethodGet, "https://kiff.dev/pricing", nil)
	r.AddCookie(&http.Cookie{Name: hint.Name, Value: hint.Value})
	if _, err := m.Read(r); err == nil {
		t.Fatal("Read accepted the signed-in hint as a session")
	}
	if !m.SignedIn(r) {
		t.Error("SignedIn = false with a live hint")
	}
	// The hint copied under the session's name isn't one either.
	r2 := httptest.NewRequest(http.MethodGet, "https://app.kiff.dev/dashboard", nil)
	r2.AddCookie(&http.Cookie{Name: session.HostCookieName, Value: hint.Value})
	if _, err := m.Read(r2); err == nil {
		t.Fatal("Read accepted the hint's value as a session")
	}
	// Past its time, the hint says nothing.
	later, _ := session.NewManager([]byte(testSecretA), session.WithSecure(true), session.WithDomain(".kiff.dev"), session.WithClock(func() time.Time { return now.Add(2 * time.Hour) }))
	if later.SignedIn(r) {
		t.Error("SignedIn = true with an expired hint")
	}
	// A hint not sealed by this deploy says nothing.
	r3 := httptest.NewRequest(http.MethodGet, "https://kiff.dev/", nil)
	r3.AddCookie(&http.Cookie{Name: session.SignedInCookieName, Value: "2099-01-01T00:00:00Z"})
	if m.SignedIn(r3) {
		t.Error("SignedIn = true with an unsealed hint")
	}
}

// Over HTTPS, a kiff_session an earlier deploy set for the whole domain is never a session, and DropOld clears it,
// with its Domain and host-only.
func TestRead_TheOldDomainCookieIsSignedOutAndCleared(t *testing.T) {
	t.Parallel()
	m := newSecureManager(t, session.WithDomain(".kiff.dev"))
	// A valid session's value, as the earlier deploy set it under the old name.
	value := issueValue(t, m, aliceFor(time.Hour))
	r := httptest.NewRequest(http.MethodGet, "https://app.kiff.dev/dashboard", nil)
	r.AddCookie(&http.Cookie{Name: session.CookieName, Value: value})
	if _, err := m.Read(r); err == nil {
		t.Fatal("Read accepted the old domain-wide cookie")
	}
	if m.SignedIn(r) {
		t.Error("SignedIn = true with only the old cookie")
	}
	rec := httptest.NewRecorder()
	m.DropOld(rec, r)
	assertClearsOld(t, rec)

	// A request without it clears nothing.
	rec = httptest.NewRecorder()
	m.DropOld(rec, httptest.NewRequest(http.MethodGet, "https://kiff.dev/", nil))
	if n := len(rec.Result().Cookies()); n != 0 {
		t.Errorf("DropOld with no old cookie set %d cookies", n)
	}
}

// Sign-in and sign-out clear the old domain-wide cookie too; sign-out clears the session and the hint.
func TestIssueAndClear_ClearTheOldDomainCookie(t *testing.T) {
	t.Parallel()
	m := newSecureManager(t, session.WithDomain(".kiff.dev"))
	rec := httptest.NewRecorder()
	if err := m.Issue(rec, aliceFor(time.Hour)); err != nil {
		t.Fatal(err)
	}
	assertClearsOld(t, rec)

	rec = httptest.NewRecorder()
	m.Clear(rec)
	assertClearsOld(t, rec)
	byName := cookiesByName(rec)
	if c := byName[session.HostCookieName]; len(c) != 1 || c[0].MaxAge >= 0 || c[0].Domain != "" {
		t.Errorf("Clear's %s: %v", session.HostCookieName, rec.Result().Header["Set-Cookie"])
	}
	if c := byName[session.SignedInCookieName]; len(c) != 1 || c[0].MaxAge >= 0 || c[0].Domain != "kiff.dev" {
		t.Errorf("Clear's %s: %v", session.SignedInCookieName, rec.Result().Header["Set-Cookie"])
	}
}

func assertClearsOld(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var domain, hostOnly bool
	for _, c := range cookiesByName(rec)[session.CookieName] {
		if c.MaxAge >= 0 {
			continue
		}
		switch c.Domain {
		case "kiff.dev":
			domain = true
		case "":
			hostOnly = true
		}
	}
	if !domain || !hostOnly {
		t.Errorf("the old %s isn't cleared both ways (Domain %v, host-only %v): %v", session.CookieName, domain, hostOnly, rec.Result().Header["Set-Cookie"])
	}
}

// kiff_flash is set host-only, and read once it is cleared host-only and for the parent domain an earlier deploy set
// it for.
func TestFlash_IsHostOnly(t *testing.T) {
	t.Parallel()
	m := newSecureManager(t, session.WithDomain(".kiff.dev"))
	rec := httptest.NewRecorder()
	if err := m.IssueFlash(rec, session.Flash{Kind: session.FlashNotice}); err != nil {
		t.Fatal(err)
	}
	set := cookiesByName(rec)[session.FlashCookieName]
	if len(set) != 1 || set[0].Domain != "" {
		t.Fatalf("Set-Cookie: %v, want one host-only %s", rec.Result().Header["Set-Cookie"], session.FlashCookieName)
	}
	r := httptest.NewRequest(http.MethodGet, "https://app.kiff.dev/dashboard", nil)
	r.AddCookie(&http.Cookie{Name: set[0].Name, Value: set[0].Value})
	rec = httptest.NewRecorder()
	if _, ok := m.ReadFlash(rec, r); !ok {
		t.Fatal("ReadFlash: no flash")
	}
	var domain, hostOnly bool
	for _, c := range cookiesByName(rec)[session.FlashCookieName] {
		domain = domain || c.Domain == "kiff.dev" && c.MaxAge < 0
		hostOnly = hostOnly || c.Domain == "" && c.MaxAge < 0
	}
	if !domain || !hostOnly {
		t.Errorf("ReadFlash's clears: %v", rec.Result().Header["Set-Cookie"])
	}
}

// decodePayload is a sealed or signed value's payload, which is readable: signed, not encrypted.
func decodePayload(t *testing.T, v string) string {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(strings.SplitN(v, ".", 2)[0])
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	return string(b)
}
