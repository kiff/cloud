package handlers

import (
	"net/http"
	"regexp"
	"strings"
)

// tafs on the web (kiff/tafs/docs/web.md) is a page on its own origin that
// signs in with the apps' sign-in and reads as a view-only device. A browser
// lets that page read KIFF's answers only when KIFF says so, so WebCORS says
// so for that one origin, matched whole, and only on the routes the page
// calls: each is proved by a bearer or the device's signature, never by a
// cookie, so the answer is never sent with credentials and `*` is never said.
// The sign-in page and /oauth/authorize are never on the list: the page goes
// there as a navigation, not a request it reads.

// WebOrigin is tafs on the web's origin, the only one that people's KIFF answers (WebCORS).
const WebOrigin = "https://tafs.kiff.dev"

// webRoutes are the routes tafs on the web calls, by method and path, and
// the request headers each may send beyond the ones a browser always may.
var webRoutes = map[string]string{
	"GET /v1/auth/app/terms":      "",
	"POST /v1/auth/app/token":     "content-type",
	"GET /v1/me":                  "authorization, kiff-device-signature",
	"POST /v1/auth/device/logout": "authorization, content-type",
	// Adding this browser with the phone: the claim, unauthenticated, with its proof.
	"POST /v1/pair/claim": "content-type",
	// Needs you: the held calls, read signed.
	"GET /v1/me/card-exceptions": "authorization, kiff-device-signature",
	// Asking the phone: the ask, signed by the device key.
	"POST /v1/me/asks": "authorization, content-type, kiff-device-signature",
	// Home and the Overview: which tafs the person may use or manage, and who uses each (the account's groups and
	// people), each read signed, as the Mac reads them.
	"GET /v1/me/access":      "authorization, kiff-device-signature",
	"GET /v1/groups":         "authorization, kiff-device-signature",
	"GET /v1/tenant/members": "authorization, kiff-device-signature",
	// Plan & usage: the plan and its billing, read signed.
	"GET /v1/me/usage": "authorization, kiff-device-signature",
}

// webRoutePatterns are the web's routes with an id in their path, each
// anchored at both ends and matched with its method only.
var webRoutePatterns = []struct {
	method  string
	path    *regexp.Regexp
	headers string
}{
	// Refuse, signed by the device key.
	{http.MethodPost, regexp.MustCompile(`^/v1/me/card-exceptions/[^/]+/reject$`), "authorization, content-type, kiff-device-signature"},
	// An ask's status, and its Cancel.
	{http.MethodGet, regexp.MustCompile(`^/v1/me/asks/[^/]+$`), "authorization, kiff-device-signature"},
	{http.MethodPost, regexp.MustCompile(`^/v1/me/asks/[^/]+/cancel$`), "authorization, content-type, kiff-device-signature"},
	// Your step: the hand-off read for its version, and the person's Done or Skip it, signed by the device key
	// (kiff.handoff.v1). Answering a step grants nothing, so a view device answers it as any other.
	{http.MethodGet, regexp.MustCompile(`^/v1/me/handoffs/[^/]+$`), "authorization, kiff-device-signature"},
	{http.MethodPost, regexp.MustCompile(`^/v1/me/handoffs/[^/]+/answer$`), "authorization, content-type, kiff-device-signature"},
	// Reads only, each signed: a taf's grants (who uses it, on the Overview), a call's receipt (the receipt sheet's
	// bytes, checked on the page), and a draft of Cards (Coach's cards). Never a draft's confirm, redraft or discard,
	// and never a grant's change: those stay the approving device's.
	{http.MethodGet, regexp.MustCompile(`^/v1/agents/[^/]+/grants$`), "authorization, kiff-device-signature"},
	{http.MethodGet, regexp.MustCompile(`^/v1/receipts/[^/]+$`), "authorization, kiff-device-signature"},
	{http.MethodGet, regexp.MustCompile(`^/v1/me/agent-drafts/[^/]+$`), "authorization, kiff-device-signature"},
}

// webRoute is the route key for a request, or for the request a preflight
// asks about.
func webRoute(r *http.Request) (string, bool) {
	method := r.Method
	if method == http.MethodOptions {
		method = strings.ToUpper(strings.TrimSpace(r.Header.Get("Access-Control-Request-Method")))
	}
	key := method + " " + r.URL.Path
	if _, ok := webRoutes[key]; ok {
		return key, true
	}
	for _, p := range webRoutePatterns {
		if method == p.method && p.path.MatchString(r.URL.Path) {
			return key, true
		}
	}
	return key, false
}

// webRouteHeaders are the request headers a web route may send.
func webRouteHeaders(key string) string {
	if h, ok := webRoutes[key]; ok {
		return h
	}
	method, path, _ := strings.Cut(key, " ")
	for _, p := range webRoutePatterns {
		if method == p.method && p.path.MatchString(path) {
			return p.headers
		}
	}
	return ""
}

// WebCORS answers the preflights of tafs on the web, at the origin tafsWeb, itself (before any auth: a
// browser sends them with no bearer) and lets the page read the answers of
// its routes. Any other origin, route or method gets nothing from it: next
// answers as it always has.
func WebCORS(tafsWeb string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == "" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Origin")
		key, ok := webRoute(r)
		if !ok || r.Header.Get("Origin") != tafsWeb {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", tafsWeb)
		if r.Method == http.MethodOptions {
			if headers := webRouteHeaders(key); headers != "" {
				w.Header().Set("Access-Control-Allow-Headers", headers)
			}
			w.Header().Set("Access-Control-Allow-Methods", strings.SplitN(key, " ", 2)[0])
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
