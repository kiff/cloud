package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The sign-in callback loads the provider's script at the version the sign-in
// form pins, never @latest: a new provider release is a reviewed change.
func TestSignInCallbackLoadsThePinnedScript(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := renderCallbackPage(rec, callbackPageData{FrontendAPI: "clerk.example", PublishableKey: "pk_test"}); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	if want := "https://clerk.example/npm/@clerk/clerk-js@" + providerScriptVersion + "/dist/clerk.browser.js"; !strings.Contains(body, want) {
		t.Errorf("the callback page doesn't load %s", want)
	}
	if strings.Contains(body, "@latest") {
		t.Error("the callback page loads a provider script at @latest")
	}
}
