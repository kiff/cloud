package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/api/internal/handlers"
)

func corsRun(method, path, origin, asks string) (*httptest.ResponseRecorder, bool) {
	reached := false
	h := handlers.WebCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusTeapot)
	}))
	r := httptest.NewRequest(method, path, nil)
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if asks != "" {
		r.Header.Set("Access-Control-Request-Method", asks)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w, reached
}

// The web's own origin reads its routes' answers: echoed, never `*`, never
// with credentials, and its preflight is answered before any auth.
func TestTheWebsOriginReadsItsRoutes(t *testing.T) {
	w, reached := corsRun(http.MethodGet, "/v1/me", handlers.WebOrigin, "")
	if !reached || w.Header().Get("Access-Control-Allow-Origin") != handlers.WebOrigin || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("GET /v1/me: %v %v", reached, w.Header())
	}
	w, reached = corsRun(http.MethodOptions, "/v1/me", handlers.WebOrigin, "GET")
	if reached || w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Headers") != "authorization, kiff-device-signature" ||
		w.Header().Get("Access-Control-Allow-Methods") != "GET" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("preflight: %v %d %v", reached, w.Code, w.Header())
	}
	for _, route := range [][2]string{{"POST", "/v1/auth/app/token"}, {"GET", "/v1/auth/app/terms"}, {"POST", "/v1/auth/device/logout"}} {
		if w, _ := corsRun(route[0], route[1], handlers.WebOrigin, ""); w.Header().Get("Access-Control-Allow-Origin") != handlers.WebOrigin {
			t.Fatalf("%v: %v", route, w.Header())
		}
	}
}

// Any other origin, a look-alike, another route, or another method on a
// listed path gets nothing from it, and goes on as it always has.
func TestNothingElseGetsTheWebsCORS(t *testing.T) {
	cases := []struct{ method, path, origin, asks string }{
		{"GET", "/v1/me", "https://tafs.kiff.dev.evil", ""},
		{"GET", "/v1/me", "https://evil.example", ""},
		{"GET", "/v1/me", "http://tafs.kiff.dev", ""},
		{"GET", "/v1/me", "https://tafs.kiff.dev/", ""},
		{"GET", "/oauth/authorize", handlers.WebOrigin, ""},
		// The browser never approves: approve-once goes through an ask the phone signs.
		{"POST", "/v1/me/card-exceptions/exc_1/approve-once", handlers.WebOrigin, ""},
		{"OPTIONS", "/v1/me/card-exceptions/exc_1/approve-once", handlers.WebOrigin, "POST"},
		// Nor approves a pairing (the phone does), nor adds a passkey.
		{"POST", "/v1/me/pairings", handlers.WebOrigin, ""},
		{"POST", "/v1/me/passkeys", handlers.WebOrigin, ""},
		// Look-alikes of the routes with an id: anchored at both ends, one segment only.
		{"POST", "/v1/me/card-exceptions/exc_1/reject/x", handlers.WebOrigin, ""},
		{"POST", "/v1/me/card-exceptions//reject", handlers.WebOrigin, ""},
		{"POST", "/v1/me/card-exceptions/a/b/reject", handlers.WebOrigin, ""},
		{"GET", "/v1/me/asks/a/b", handlers.WebOrigin, ""},
		{"GET", "/v1/me/asks/", handlers.WebOrigin, ""},
		{"POST", "/v1/me/asks/a/cancel/x", handlers.WebOrigin, ""},
		// Only each route's own method.
		{"DELETE", "/v1/me/asks/ask_1", handlers.WebOrigin, ""},
		{"OPTIONS", "/v1/me/asks/ask_1", handlers.WebOrigin, "POST"},
		{"GET", "/v1/me/card-exceptions/exc_1/reject", handlers.WebOrigin, ""},
		{"POST", "/v1/me/card-exceptions", handlers.WebOrigin, ""},
		{"GET", "/v1/pair/claim", handlers.WebOrigin, ""},
		// A step's check is the taf's, never the browser's; nor is the list.
		{"POST", "/v1/me/handoffs/hof_1/check", handlers.WebOrigin, ""},
		{"GET", "/v1/me/handoffs", handlers.WebOrigin, ""},
		{"POST", "/v1/me/handoffs/hof_1/answer/x", handlers.WebOrigin, ""},
		{"POST", "/v1/me/handoffs/a/b/answer", handlers.WebOrigin, ""},
		{"GET", "/v1/me/handoffs/a/b", handlers.WebOrigin, ""},
		{"POST", "/v1/me/handoffs//answer", handlers.WebOrigin, ""},
		{"DELETE", "/v1/me", handlers.WebOrigin, ""},
		{"OPTIONS", "/v1/me", handlers.WebOrigin, "DELETE"},
		{"OPTIONS", "/v1/me/devices", handlers.WebOrigin, "GET"},
	}
	for _, c := range cases {
		w, reached := corsRun(c.method, c.path, c.origin, c.asks)
		if !reached || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("%+v: reached %v, %v", c, reached, w.Header())
		}
	}
}

// A request with no Origin (the apps, the CLI) passes untouched.
func TestNoOriginPassesUntouched(t *testing.T) {
	w, reached := corsRun(http.MethodGet, "/v1/me", "", "")
	if !reached || len(w.Header()) != 0 {
		t.Fatalf("%v %v", reached, w.Header())
	}
}

// Adding this browser with the phone, Needs you, Refuse and asking the phone:
// each route with its own method and headers, and its preflight answered.
func TestTheWebsOriginReadsItsPairingHeldAndAskRoutes(t *testing.T) {
	for _, c := range []struct{ method, path, headers string }{
		{"POST", "/v1/pair/claim", "content-type"},
		{"GET", "/v1/me/card-exceptions", "authorization, kiff-device-signature"},
		{"POST", "/v1/me/card-exceptions/exc_1/reject", "authorization, content-type, kiff-device-signature"},
		{"POST", "/v1/me/asks", "authorization, content-type, kiff-device-signature"},
		{"GET", "/v1/me/asks/ask_1", "authorization, kiff-device-signature"},
		{"POST", "/v1/me/asks/ask_1/cancel", "authorization, content-type, kiff-device-signature"},
		{"GET", "/v1/me/handoffs/hof_1", "authorization, kiff-device-signature"},
		{"POST", "/v1/me/handoffs/hof_1/answer", "authorization, content-type, kiff-device-signature"},
	} {
		w, reached := corsRun(c.method, c.path, handlers.WebOrigin, "")
		if !reached || w.Header().Get("Access-Control-Allow-Origin") != handlers.WebOrigin {
			t.Fatalf("%s %s: %v %v", c.method, c.path, reached, w.Header())
		}
		w, reached = corsRun(http.MethodOptions, c.path, handlers.WebOrigin, c.method)
		if reached || w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Methods") != c.method ||
			w.Header().Get("Access-Control-Allow-Headers") != c.headers || w.Header().Get("Access-Control-Allow-Credentials") != "" {
			t.Fatalf("preflight %s %s: %v %d %v", c.method, c.path, reached, w.Code, w.Header())
		}
	}
	// The held calls' read takes its query; the path alone decides.
	if w, _ := corsRun(http.MethodGet, "/v1/me/card-exceptions?status=held", handlers.WebOrigin, ""); w.Header().Get("Access-Control-Allow-Origin") != handlers.WebOrigin {
		t.Fatalf("with its query: %v", w.Header())
	}
}
