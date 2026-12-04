package handlers

import (
	"net/http"
	"strings"

	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/session"
)

// MarkSignIn tells the site nav whether to offer Sign in or Your account.
// It only reads cookies (no call, no store): a valid session, or on the
// site's other hosts the signed-in hint, is SignedIn, anything else
// SignedOut. With no session manager (sign-in isn't mounted) every request
// stays SignInOff and the nav shows no button. An earlier deploy's session
// cookie for the whole domain is cleared wherever it's seen.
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
			sessions.DropOld(w, r)
			state := components.SignedOut
			if sessions.SignedIn(r) {
				state = components.SignedIn
				w = &privateWriter{ResponseWriter: w}
			}
			next.ServeHTTP(w, r.WithContext(components.WithSignInState(r.Context(), state)))
		})
	}
}

// privateWriter makes a response private when its headers go out. A value
// that already says private or no-store stays as the handler set it.
// Anything else (missing, public, or a bare max-age, which a shared cache may
// store) becomes private, keeping its other directives and dropping public.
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
	h.Set("Cache-Control", privateCacheControl(h.Get("Cache-Control")))
}

// privateCacheControl is cc made private for one browser.
func privateCacheControl(cc string) string {
	keep := []string{"private"}
	for _, d := range strings.Split(cc, ",") {
		d = strings.TrimSpace(d)
		switch name := strings.ToLower(strings.SplitN(d, "=", 2)[0]); name {
		case "":
		case "private", "no-store":
			return cc
		case "public", "s-maxage":
			// shared-cache directives have no place on a private page
		default:
			keep = append(keep, d)
		}
	}
	return strings.Join(keep, ", ")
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
