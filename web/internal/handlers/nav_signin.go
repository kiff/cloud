package handlers

import (
	"net/http"
	"strings"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/session"
)

// MarkSignIn tells the site nav whether to offer Sign in or Your account.
// It only reads the session cookie (no call, no store): a valid session is
// SignedIn, anything else SignedOut. With no session manager (sign-in isn't
// mounted) every request stays SignInOff and the nav shows no button.
//
// A page rendered for a signed-in browser carries its own words, so it's
// marked Cache-Control: private, overriding a public one, and a shared
// cache never hands one person's "Your account" to someone else. Static
// files are left alone: they never draw the nav.
func MarkSignIn(sessions *session.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if sessions == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/static/") {
				next.ServeHTTP(w, r)
				return
			}
			state := components.SignedOut
			if _, err := sessions.Read(r); err == nil {
				state = components.SignedIn
				w = &privateWriter{ResponseWriter: w}
			}
			next.ServeHTTP(w, r.WithContext(components.WithSignInState(r.Context(), state)))
		})
	}
}

// privateWriter makes a response private when its headers go out: a missing
// or public Cache-Control becomes "private"; no-store and other private
// values stay as the handler set them.
type privateWriter struct {
	http.ResponseWriter
	marked bool
}

func (p *privateWriter) mark() {
	if p.marked {
		return
	}
	p.marked = true
	h := p.Header()
	if cc := h.Get("Cache-Control"); cc == "" || strings.Contains(strings.ToLower(cc), "public") {
		h.Set("Cache-Control", "private")
	}
}

func (p *privateWriter) WriteHeader(code int) {
	p.mark()
	p.ResponseWriter.WriteHeader(code)
}

func (p *privateWriter) Write(b []byte) (int, error) {
	p.mark()
	return p.ResponseWriter.Write(b)
}

// Flush keeps event streams working through the wrapper.
func (p *privateWriter) Flush() {
	p.mark()
	if f, ok := p.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (p *privateWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }
