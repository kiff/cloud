package components

import (
	"context"
	"testing"
)

// Every site language has the button's two lines, its own, never English's.
func TestNavSignInWordsInEverySiteLanguage(t *testing.T) {
	en := navSignInWords["en"]
	for _, lang := range SiteLanguages {
		w, ok := navSignInWords[lang]
		if !ok {
			t.Errorf("%s: no Sign in words", lang)
			continue
		}
		if w[0] == "" || w[1] == "" {
			t.Errorf("%s: an empty line: %q", lang, w)
		}
		if lang != "en" && (w[0] == en[0] || w[1] == en[1]) {
			t.Errorf("%s: English words %q", lang, w)
		}
	}
	if len(navSignInWords) != len(SiteLanguages) {
		t.Errorf("%d languages have words, want the %d site languages", len(navSignInWords), len(SiteLanguages))
	}
}

// Unmarked, a request offers no button; a language without words gets
// English, marked as English.
func TestNavSignInStates(t *testing.T) {
	if _, _, _, ok := NavSignIn(context.Background()); ok {
		t.Error("an unmarked request offers a button")
	}
	ctx := WithCanonicalPath(WithSignInState(context.Background(), SignedOut), "/ko/privacy")
	href, label, lang, ok := NavSignIn(ctx)
	if !ok || href != "/sign-in" || label != "Sign in" || lang != "en" {
		t.Errorf("Korean page: got %q %q %q %v, want /sign-in, Sign in, en", href, label, lang, ok)
	}
	ctx = WithCanonicalPath(WithSignInState(context.Background(), SignedIn), "/pt-br/privacy")
	if _, label, lang, _ := NavSignIn(ctx); label != "A sua conta" || lang != "pt" {
		t.Errorf("Brazilian Portuguese page: got %q in %q, want pt's words", label, lang)
	}
}
