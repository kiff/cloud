package components

import (
	"context"

	"github.com/a-h/templ"
)

// SignInState is what the site nav knows about the visitor: whether sign-in
// is offered at all, and whether this browser already holds a session.
type SignInState int

const (
	// SignInOff: sign-in isn't mounted (no auth provider), so the nav offers
	// no button. It's the zero value, so a request nobody marked shows none.
	SignInOff SignInState = iota
	// SignedOut: sign-in is offered and this browser has no valid session.
	SignedOut
	// SignedIn: this browser holds a valid session.
	SignedIn
)

type signInStateKey struct{}

// WithSignInState records what the nav shows for this request.
func WithSignInState(ctx context.Context, s SignInState) context.Context {
	return context.WithValue(ctx, signInStateKey{}, s)
}

// SignInStateFrom is the request's sign-in state, SignInOff when unmarked.
func SignInStateFrom(ctx context.Context) SignInState {
	s, _ := ctx.Value(signInStateKey{}).(SignInState)
	return s
}

// navSignInWords are the nav button's words in each site language: "Sign in"
// signed out, "Your account" signed in. They follow the glossary's "Sign in
// again" row and each language's voice (du, vous, tú, tu, European Portuguese
// formal, je, Ty).
var navSignInWords = map[string][2]string{
	"en": {"Sign in", "Your account"},
	"de": {"Anmelden", "Dein Konto"},
	"fr": {"Se connecter", "Votre compte"},
	"es": {"Iniciar sesión", "Tu cuenta"},
	"it": {"Accedi", "Il tuo account"},
	"pt": {"Iniciar sessão", "A sua conta"},
	"nl": {"Inloggen", "Je account"},
	"pl": {"Zaloguj się", "Twoje konto"},
}

// NavSignIn is the nav's sign-in button for this request: its link, its
// words in the page's language (English for a language without them, with
// lang "en"), and that language. ok is false when sign-in isn't offered.
func NavSignIn(ctx context.Context) (href, label, lang string, ok bool) {
	state := SignInStateFrom(ctx)
	if state == SignInOff {
		return "", "", "", false
	}
	lang = PageLanguage(ctx)
	if base, isVariant := VariantBase(lang); isVariant {
		lang = base
	}
	w, has := navSignInWords[lang]
	if !has {
		lang, w = "en", navSignInWords["en"]
	}
	if state == SignedIn {
		return "/dashboard", w[1], lang, true
	}
	return "/sign-in", w[0], lang, true
}

// navSignInAttrs gives the button its own language: the rest of the nav is
// English (chromeLang), the button speaks the page's.
func navSignInAttrs(lang string) templ.Attributes {
	return templ.Attributes{"lang": lang}
}
