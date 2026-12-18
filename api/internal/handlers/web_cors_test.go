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
		{"POST", "/v1/me/asks", handlers.WebOrigin, ""},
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
