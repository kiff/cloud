package handlers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/auth"
	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/words"
)

// The tafs apps' sign-in page (/sign-in/app, apps/api's appsignin): the page
// the app's sheet opens on once /oauth/authorize has kept its request. It
// signs the person in on this page, in the app's language, then answers the
// request through the API, which sends the sheet back to the app with a code.
//
// It never answers for the person without them acting (RFC 8252 §8.6: another
// app can claim a private-use redirect). A person with no KIFF session signs
// in on the form, and only a sign-in made for this request, in a browser that
// was shown the form for it, comes back to an approve: a cookie bound to the
// request, used once, and the session's own SignedInFor, both checked here
// before the API is called. The API's recent sign-in check holds the rest. A
// person signed in any other way is asked, "Continue as …", never approved
// automatically.
const (
	appSignInPath = "/sign-in/app"
	// appSignInCookie marks that this browser was shown the form for one
	// request: "<request>.<unix seconds>", sealed with the session secret
	// (session.Manager.Seal), so it can't be forged or carried over.
	appSignInCookie = "kiff_app_signin"
	// appSignInSeal is the mark's purpose for Seal.
	appSignInSeal = "app-signin-form"
	// appSignInHeldCookie marks a browser that opened the page for a request:
	// only such a browser's page closes the request after a failure
	// (closeFailed), never a POST that only carries its id. It proves this
	// browser opened the page for the id, not that it's the app's own sheet: a
	// second browser with the id and a KIFF session could still close it and
	// get its state back, never a code. The id travels only in the app's
	// sheet, so that's the reach /deny already has.
	appSignInHeldCookie = "kiff_app_signin_held"
	// appSignInHeldSeal is the held mark's purpose for Seal.
	appSignInHeldSeal = "app-signin-held"
	// appSignInFormTTL is how long the form's mark holds: a request lives as
	// long (apps/api's appsignin.RequestTTL).
	appSignInFormTTL = 10 * time.Minute
	// appRedirectPrefix is where the API may send the sheet: the app's own
	// redirect (appsignin.RedirectURI), nowhere else.
	appRedirectPrefix = appScheme + "/oauth?"
	// webOrigin is tafs on the web, the API's second way back
	// (apps/api's appsignin.WebRedirectURI, "https://tafs.kiff.dev/"): a
	// browser page of its own, matched whole like the app's.
	webOrigin = "https://tafs.kiff.dev"
	// webRedirectPrefix is where the API may send a web request's sheet:
	// that page's root with its answer, nowhere else on that host.
	webRedirectPrefix = webOrigin + "/?"
	// appScheme is the apps' return scheme, the same on every platform. The
	// page's form-action allows it, and only it, beside the page itself:
	// "Continue as" is a form whose answer redirects to the app, and a
	// browser holds a form's redirect to form-action too.
	appScheme = "dev.kiff.tafs:"
	// appBackToApp is where "Back to the app" sends the sheet when there's
	// nothing left to do here: the app's own redirect, as a cancel. The
	// request is spent or unknown, so there's no state to send; the app
	// takes it as "signing in didn't go on" and lets the person start again.
	appBackToApp = template.URL("dev.kiff.tafs:/oauth?error=access_denied")
	// providerScriptVersion pins the sign-in provider's browser script the
	// form loads: a new version is a reviewed change, never @latest.
	providerScriptVersion = "6.46.2"
	// providerUIVersion pins the provider's UI script, released with
	// providerScriptVersion: since its version 6 the core script carries no
	// components, so without this the form mounts nothing. Bump the two together.
	providerUIVersion = "1.44.2"
)

// SignInScript is the sign-in provider's browser script and key, for the
// form. Without one (the stub provider), the form is /sign-in's.
type SignInScript interface {
	FrontendAPI() string
	PublishableKey() string
}

// AppSignInHandler serves /sign-in/app. Off (KIFF_APP_SIGNIN, as the API's),
// the page says signing in inside the app isn't on, and does nothing else.
type AppSignInHandler struct {
	on       bool
	api      *apiclient.Client
	sessions *session.Manager
	bearers  BearerSource
	script   SignInScript
	logger   *slog.Logger
	now      func() time.Time
	// code is signing in with a code sent by email: its link sits under
	// the form when it's on.
	code *CodeSignInHandler
}

// WithCodeSignIn shows the link to a code under the form when code is on.
func (h *AppSignInHandler) WithCodeSignIn(code *CodeSignInHandler) *AppSignInHandler {
	h.code = code
	return h
}

// NewAppSignInHandler wires the page; on is KIFF_APP_SIGNIN. provider's
// script is used when it has one.
func NewAppSignInHandler(on bool, api *apiclient.Client, sessions *session.Manager, bearers BearerSource, provider auth.Provider, logger *slog.Logger) *AppSignInHandler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &AppSignInHandler{on: on, api: api, sessions: sessions, bearers: bearers, logger: logger, now: time.Now}
	if s, ok := provider.(SignInScript); ok && s.FrontendAPI() != "" && s.PublishableKey() != "" {
		h.script = s
	}
	return h
}

// Register mounts the page and its two answers.
func (h *AppSignInHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+appSignInPath, h.show)
	mux.HandleFunc("POST "+appSignInPath, h.answer)
}

// appSignInView is what the page shows.
type appSignInView struct {
	Lang    string
	W       words.AppSignIn
	Request string
	// Form: the sign-in form, with the provider's script and key, the email
	// to prefill, and where it goes once signed in.
	Form                        bool
	FrontendAPI, PublishableKey string
	Hint, Done                  string
	// Email: "Continue as" this person.
	Email string
	// Other is where "Use another account" goes.
	Other string
	// Stopped is why there's nothing to do here but go back to the app, and
	// Back is the button that does.
	Stopped string
	Back    template.URL
	// Nonce lets the page's own script run under its CSP; ScriptVersion and
	// UIVersion are the provider's core and UI scripts' pinned versions.
	Nonce, ScriptVersion, UIVersion string
	// CodeLink is signing in with a code sent by email, for this request,
	// and CodeWords its link's words; empty when it's off.
	CodeLink, CodeWords string
	// Open is the app's own redirect, once the person approved in a
	// computer's browser: the page says they're signed in and opens it
	// itself, with a link to it if the app didn't open (signedInPage).
	Open template.URL
	// Accounts is the person's live accounts to choose from, when their
	// sign-in is on more than one: each signs the app in to that account.
	Accounts []appSignInAccount
}

// appSignInAccount is one account on the choice: its id, which the API checks
// against the person's memberships, and its name.
type appSignInAccount struct{ TenantID, Name string }

func (h *AppSignInHandler) show(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	request := strings.TrimSpace(q.Get("request"))
	lang := appSignInLang(r)
	v := appSignInView{Lang: lang, W: words.AppSignInIn(lang), Request: request}
	if !h.on {
		v.Stopped = v.W.Off
		h.render(w, r, http.StatusNotFound, v)
		return
	}
	if !requestShaped(request) {
		v.Stopped = v.W.Expired
		h.render(w, r, http.StatusBadRequest, v)
		return
	}
	h.markHeld(w, r, request)
	s, err := h.sessions.Read(r)
	if err != nil {
		h.showForm(w, r, v, q.Get("login_hint"))
		return
	}
	// Back from the form shown for this request, signed in for it: answer it
	// now, once.
	if h.takeFormMark(w, r, request) && s.SignedInFor == request {
		h.approve(w, r, s, v)
		return
	}
	v.Email = s.Email
	v.Other = "/sign-out?next=" + url.QueryEscape(h.back(request, lang))
	h.render(w, r, http.StatusOK, v)
}

// answer is the person's "Continue as" or "Cancel": a tap on this page, so a
// POST from anywhere else is refused (the server's SameOriginOnly does too).
func (h *AppSignInHandler) answer(w http.ResponseWriter, r *http.Request) {
	if !fromThisPage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	request := strings.TrimSpace(r.PostFormValue("request"))
	lang := appSignInLang(r)
	v := appSignInView{Lang: lang, W: words.AppSignInIn(lang), Request: request}
	if !h.on {
		v.Stopped = v.W.Off
		h.render(w, r, http.StatusNotFound, v)
		return
	}
	if !requestShaped(request) {
		v.Stopped = v.W.Expired
		h.render(w, r, http.StatusBadRequest, v)
		return
	}
	s, err := h.sessions.Read(r)
	if err != nil {
		http.Redirect(w, r, h.back(request, lang), http.StatusSeeOther)
		return
	}
	if r.PostFormValue("answer") == "cancel" {
		h.deny(w, r, s, v)
		return
	}
	if account := strings.TrimSpace(r.PostFormValue("account")); account != "" {
		if !accountShaped(account) {
			v.Stopped = v.W.Failed
			h.render(w, r, http.StatusBadRequest, v)
			return
		}
		h.answerWith(w, r, s, v, func(ctx context.Context, bearer, request string) (string, error) {
			return h.api.ApproveAppSignInTo(ctx, bearer, request, account)
		}, true)
		return
	}
	h.approve(w, r, s, v)
}

// accountShaped is an account id as KIFF makes them: nothing else is sent on.
func accountShaped(s string) bool {
	if len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// showForm shows the sign-in form and marks this browser as shown it for the
// request. A provider session left in the browser is signed out before the
// form mounts, so nothing passes without the person signing in here.
func (h *AppSignInHandler) showForm(w http.ResponseWriter, r *http.Request, v appSignInView, hint string) {
	http.SetCookie(w, &http.Cookie{
		Name: appSignInCookie, Value: h.sessions.Seal(appSignInSeal, v.Request+"."+strconv.FormatInt(h.now().Unix(), 10)),
		Path: appSignInPath, MaxAge: int(appSignInFormTTL.Seconds()),
		HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteLaxMode,
	})
	back := h.back(v.Request, v.Lang)
	if h.script == nil {
		http.Redirect(w, r, "/sign-in?next="+url.QueryEscape(back), http.StatusFound)
		return
	}
	v.Form = true
	v.FrontendAPI, v.PublishableKey, v.ScriptVersion, v.UIVersion = h.script.FrontendAPI(), h.script.PublishableKey(), providerScriptVersion, providerUIVersion
	v.Hint = hint
	if link := h.code.CodeLink(back, v.Lang); link != "" {
		v.CodeLink, v.CodeWords = link, words.CodeSignInIn(v.Lang).Link
	}
	// The provider sends the browser to the callback, which mints KIFF's
	// session and comes back here.
	v.Done = "/sign-in/callback?next=" + url.QueryEscape(back)
	h.render(w, r, http.StatusOK, v)
}

// markHeld marks this browser as having opened the page for request, the
// first time it does (appSignInHeldCookie says what that proves).
func (h *AppSignInHandler) markHeld(w http.ResponseWriter, r *http.Request, request string) {
	if h.holds(r, request) {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: appSignInHeldCookie, Value: h.sessions.Seal(appSignInHeldSeal, request+"."+strconv.FormatInt(h.now().Unix(), 10)),
		Path: appSignInPath, MaxAge: int(appSignInFormTTL.Seconds()),
		HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteLaxMode,
	})
}

// holds reports whether this browser opened the page for request, recently.
func (h *AppSignInHandler) holds(r *http.Request, request string) bool {
	c, err := r.Cookie(appSignInHeldCookie)
	if err != nil {
		return false
	}
	return h.markFor(appSignInHeldSeal, c.Value, request)
}

// markFor reports whether a sealed mark names request and is recent.
func (h *AppSignInHandler) markFor(seal, value, request string) bool {
	mark, ok := h.sessions.Open(seal, value)
	if !ok {
		return false
	}
	id, at, ok := strings.Cut(mark, ".")
	if !ok || id != request {
		return false
	}
	sec, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return false
	}
	shown := time.Unix(sec, 0)
	return !shown.After(h.now()) && h.now().Sub(shown) < appSignInFormTTL
}

// takeFormMark reports whether this browser was shown the form for request,
// recently, and clears the mark either way: it's used once.
func (h *AppSignInHandler) takeFormMark(w http.ResponseWriter, r *http.Request, request string) bool {
	c, err := r.Cookie(appSignInCookie)
	if err != nil {
		return false
	}
	http.SetCookie(w, &http.Cookie{Name: appSignInCookie, Value: "", Path: appSignInPath, MaxAge: -1,
		HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteLaxMode})
	return h.markFor(appSignInSeal, c.Value, request)
}

func (h *AppSignInHandler) approve(w http.ResponseWriter, r *http.Request, s session.Session, v appSignInView) {
	h.answerWith(w, r, s, v, h.api.ApproveAppSignIn, true)
}

func (h *AppSignInHandler) deny(w http.ResponseWriter, r *http.Request, s session.Session, v appSignInView) {
	h.answerWith(w, r, s, v, h.api.DenyAppSignIn, false)
}

// answerWith answers the request through the API and sends the sheet where
// it says, which can only be the app's own redirect. An approval in a
// computer's browser (signedInPage) is a page that says the person is signed
// in and opens the app itself: a bare redirect hands the address to the app
// and leaves the browser on the last page, saying nothing. A phone's sheet
// closes on the redirect, so there it stays a redirect, as does a cancel.
func (h *AppSignInHandler) answerWith(w http.ResponseWriter, r *http.Request, s session.Session, v appSignInView,
	call func(ctx context.Context, bearer, request string) (string, error), approved bool) {
	if h.api == nil {
		v.Stopped = v.W.Failed
		h.render(w, r, http.StatusServiceUnavailable, v)
		return
	}
	bearer, err := h.bearerFor(r, s)
	if err != nil {
		h.sessions.Clear(w)
		http.Redirect(w, r, h.back(v.Request, v.Lang), http.StatusSeeOther)
		return
	}
	to, err := call(r.Context(), bearer, v.Request)
	switch {
	case err == nil && strings.HasPrefix(to, webRedirectPrefix):
		// tafs on the web's own page: the browser goes back to it, always,
		// since it's a page and not an app the browser hands off to.
		http.Redirect(w, r, to, http.StatusSeeOther)
	case err == nil && strings.HasPrefix(to, appRedirectPrefix) && approved && signedInPage(r):
		// The address is the app's own redirect, checked just above.
		v.Open = template.URL(to)
		h.render(w, r, http.StatusOK, v)
	case err == nil && strings.HasPrefix(to, appRedirectPrefix):
		http.Redirect(w, r, to, http.StatusSeeOther)
	case err == nil:
		// Where, never the whole address: it may carry a code.
		where := "unparsable"
		if u, perr := url.Parse(to); perr == nil {
			where = u.Scheme + "://" + u.Host
		}
		h.logger.ErrorContext(r.Context(), "app sign-in: the API sent the sheet elsewhere", slog.String("to", where))
		v.Stopped = v.W.Failed
		h.render(w, r, http.StatusBadGateway, v)
	case errors.Is(err, apiclient.ErrUnauthorized):
		h.sessions.Clear(w)
		http.Redirect(w, r, h.back(v.Request, v.Lang), http.StatusSeeOther)
	case errors.Is(err, apiclient.ErrReauthRequired):
		// An older sign-in: sign in again on the form, then come back. The
		// API kept the request.
		http.Redirect(w, r, "/sign-out?next="+url.QueryEscape(h.back(v.Request, v.Lang)), http.StatusSeeOther)
	case errors.Is(err, apiclient.ErrAppSignInGone):
		v.Stopped = v.W.Expired
		h.render(w, r, http.StatusGone, v)
	case errors.Is(err, apiclient.ErrAppSignInOff):
		v.Stopped = v.W.Off
		h.render(w, r, http.StatusNotFound, v)
	case errors.Is(err, apiclient.ErrAppSignInTenantRequired) && approved:
		// More than one live account: the person chooses one here, in the
		// browser tab. The API kept the request, since it refused before
		// taking it.
		if accounts := h.accountsToChoose(r, bearer); len(accounts) > 1 {
			v.Email, v.Accounts = s.Email, accounts
			h.render(w, r, http.StatusOK, v)
			return
		}
		h.logger.WarnContext(r.Context(), "app sign-in: an account to name, and none to choose from")
		v.Stopped = v.W.Failed
		v.Back = h.closeFailed(r, bearer, v.Request)
		h.render(w, r, http.StatusConflict, v)
	default:
		h.logger.WarnContext(r.Context(), "app sign-in: answer failed", slog.String("err", err.Error()))
		v.Stopped = v.W.Failed
		v.Back = h.closeFailed(r, bearer, v.Request)
		h.render(w, r, refusedStatus(err), v)
	}
}

// accountsToChoose is the person's live accounts, by name: active, and not
// being deleted. Nil when they can't be read.
func (h *AppSignInHandler) accountsToChoose(r *http.Request, bearer string) []appSignInAccount {
	ms, err := h.api.MembershipsBearer(r.Context(), bearer)
	if err != nil {
		h.logger.WarnContext(r.Context(), "app sign-in: the accounts could not be read", slog.String("err", err.Error()))
		return nil
	}
	var out []appSignInAccount
	for _, m := range ms {
		if m.Status != "active" || m.Deleting || !accountShaped(m.TenantID) {
			continue
		}
		name := m.Account
		if name == "" {
			name = m.TenantID
		}
		out = append(out, appSignInAccount{TenantID: m.TenantID, Name: name})
	}
	return out
}

// closeFailed asks the API to close a request the page couldn't go on with,
// and is where "Back to the app" goes: the app's redirect with server_error
// and the app's own state, so the app says signing in didn't work. When the
// API can't close it (the request is spent, or the API is down), it's the
// plain way back, which carries no state. Only a browser that opened the page
// for the request closes it (holds), never a POST with the id alone.
func (h *AppSignInHandler) closeFailed(r *http.Request, bearer, request string) template.URL {
	if !h.holds(r, request) {
		return appBackToApp
	}
	to, err := h.api.FailAppSignIn(r.Context(), bearer, request)
	if err != nil || !wayBack(to) {
		return appBackToApp
	}
	// The address is the app's own redirect or the web's, checked just above.
	return template.URL(to)
}

// refusedStatus is the status the failed page answers with: the API's own
// refusal as it came (a 409 is a 409), and 502 when the API couldn't be
// reached, failed itself or answered nothing it should.
func refusedStatus(err error) int {
	if errors.Is(err, apiclient.ErrAppSignInTenantRequired) {
		return http.StatusConflict
	}
	var refused *apiclient.AppSignInRefused
	if errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 {
		return refused.Status
	}
	return http.StatusBadGateway
}

func (h *AppSignInHandler) bearerFor(r *http.Request, s session.Session) (string, error) {
	if h.bearers != nil {
		return h.bearers.BearerFor(r.Context(), s)
	}
	return s.Bearer, nil
}

// back is this page again for request, in lang: where sign-in, sign-out and
// "Use another account" come back to.
func (h *AppSignInHandler) back(request, lang string) string {
	q := url.Values{"request": {request}}
	if lang != "en" {
		q.Set("ui_locales", lang)
	}
	return appSignInPath + "?" + q.Encode()
}

// appSignInRequestOf is the app sign-in request a sign-in's next names
// (/sign-in/app?request=…), or "": the session it mints is signed in for it.
func appSignInRequestOf(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path != appSignInPath {
		return ""
	}
	if req := u.Query().Get("request"); requestShaped(req) {
		return req
	}
	return ""
}

// fromThisPage reports whether a POST came from this site: Sec-Fetch-Site
// where the browser sends it, else Origin, else (an old browser) yes, with
// the server's SameOriginOnly and the Lax session cookie behind it.
func fromThisPage(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
	default:
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && u.Host == r.Host
	}
	return true
}

// appSignInLang is the app's language: ui_locales when it's one of the
// site's (apps/api passes only those), else the request's.
func appSignInLang(r *http.Request) string {
	for _, l := range []string{r.URL.Query().Get("ui_locales"), r.PostFormValue("ui_locales")} {
		if l = strings.TrimSpace(l); l != "" && components.IsSiteLanguage(l) {
			return l
		}
	}
	return components.RequestLanguage(r)
}

// requestShaped reports whether s looks like apps/api's request id: URL-safe,
// of a sane length. The API decides whether it's one.
func requestShaped(s string) bool {
	if len(s) < 16 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (h *AppSignInHandler) render(w http.ResponseWriter, r *http.Request, status int, v appSignInView) {
	v.Nonce = newNonce()
	if v.Stopped != "" && v.Back == "" {
		v.Back = appBackToApp
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Never framed: a site can't lay "Continue as …" under its own bait.
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", appSignInCSP(v.FrontendAPI, v.Nonce))
	w.WriteHeader(status)
	if err := appSignInPage.Execute(w, v); err != nil {
		h.logger.ErrorContext(r.Context(), "app sign-in: render", slog.String("err", err.Error()))
	}
}

// signedInPage says the sheet is the person's own browser on Windows or
// Linux, whose apps open it for sign-in: a redirect to the app leaves that
// browser saying nothing. Every other app signs in through a system sheet
// that closes itself on the redirect, so it's never shown the page:
//   - Android, and ChromeOS, whose tafs is the Android app;
//   - an iPhone, or any browser that says it's mobile;
//   - the Mac and the iPad, whose apps sign in through the system's
//     authentication sheet (iPadOS's Safari says it's a Mac too).
func signedInPage(r *http.Request) bool {
	ua := r.UserAgent()
	for _, sheet := range []string{"Android", "CrOS", "iPhone", "iPad", "iPod", "Mobile", "Macintosh"} {
		if strings.Contains(ua, sheet) {
			return false
		}
	}
	for _, computer := range []string{"Windows NT", "X11", "Linux"} {
		if strings.Contains(ua, computer) {
			return true
		}
	}
	return false
}

// appSignInCSP is the page's policy: its own script by nonce, the provider's
// script, requests and pictures from its frontend host and the hosts its
// bot and fraud checks use (the provider's documented list), no framing, and
// forms that go only to this site or, by its redirect, back to the app
// (appScheme) or to tafs on the web (webOrigin). The server sends a form's
// answer only to appRedirectPrefix or webRedirectPrefix.
func appSignInCSP(frontendAPI, nonce string) string {
	script, connect := "'self' 'nonce-"+nonce+"'", "'self'"
	if frontendAPI != "" {
		fapi := "https://" + frontendAPI
		script += " " + fapi + " https://challenges.cloudflare.com https://*.protect.clerk.com"
		connect += " " + fapi + " https://*.protect.clerk.com:*"
	}
	return "default-src 'none'; script-src " + script + "; connect-src " + connect +
		"; img-src 'self' https://img.clerk.com; style-src 'self' 'unsafe-inline'; font-src 'self'" +
		"; frame-src https://challenges.cloudflare.com https://*.protect.clerk.com; worker-src 'self' blob:" +
		"; frame-ancestors 'none'; base-uri 'none'; form-action 'self' " + appScheme + " " + webOrigin
}

// wayBack says to is one of the API's two ways back: the app's redirect or
// tafs on the web's page, each matched from its start.
func wayBack(to string) bool {
	return strings.HasPrefix(to, appRedirectPrefix) || strings.HasPrefix(to, webRedirectPrefix)
}

// newNonce is a fresh CSP nonce, one per page.
func newNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	// URL-safe: no character html/template would write as an entity.
	return base64.RawURLEncoding.EncodeToString(b)
}

var appSignInPage = template.Must(template.New("appSignIn").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="robots" content="noindex">
  <title>{{.W.Title}}</title>
  <style>
    :root { color-scheme: light dark; --ink: #1b1b1f; --soft: #5b5b66; --bg: #ffffff; --line: #e4e4ea; --amber: #c77d00; }
    @media (prefers-color-scheme: dark) { :root { --ink: #ececf1; --soft: #a0a0ab; --bg: #111114; --line: #2a2a31; --amber: #f0a43a; } }
    body { margin: 0; font: 16px/1.45 system-ui, -apple-system, sans-serif; color: var(--ink); background: var(--bg); }
    main { max-width: 420px; margin: 0 auto; padding: 24px 16px 40px; }
    .brand { display: flex; align-items: center; gap: 8px; font-weight: 600; margin-bottom: 24px; }
    .brand img { width: 28px; height: 28px; border-radius: 7px; }
    /* The page's own elements only: the provider's form draws inside
       #sign-in, and a bare p, form or button rule would reshape its fields
       (a full-width show-password button over the password, K5, 21 Nov). */
    main > h1 { font-size: 24px; margin: 0 0 8px; }
    main > p, #not-loaded > p { color: var(--soft); margin: 0 0 20px; }
    main > form { margin: 0 0 12px; }
    .go, .no, .other { display: block; width: 100%; box-sizing: border-box; padding: 14px; border-radius: 12px; font: inherit; font-weight: 600; text-align: center; text-decoration: none; }
    .go { background: var(--amber); color: #fff; border: 0; }
    .no { background: none; color: var(--soft); border: 0; }
    .other { color: var(--ink); border: 1px solid var(--line); margin-bottom: 12px; }
    main > .close { margin: 16px 0 0; text-align: center; }
    #sign-in { min-height: 320px; }
  </style>
</head>
<body>
<main>
  <div class="brand"><img src="/static/img/tafs/tafs-icon-512.png" alt="" aria-hidden="true">tafs by KIFF</div>
  <h1>{{.W.Title}}</h1>
  {{if .Stopped}}
  <p role="alert">{{.Stopped}}</p>
  <a class="other" href="{{.Back}}">{{.W.BackToApp}}</a>
  {{else if .Open}}
  <p role="status">{{.W.SignedIn}}</p>
  <a class="go" id="open-app" href="{{.Open}}">{{.W.OpenApp}}</a>
  <p class="close">{{.W.CloseTab}}</p>
  <script nonce="{{.Nonce}}">
    // The app's own redirect, opened by the page itself; the link above is
    // there if the browser asks first or the app didn't open.
    window.location.replace(document.getElementById("open-app").href);
  </script>
  {{else if .Form}}
  <p>{{.W.Lead}}</p>
  <div id="sign-in"></div>
  {{if .CodeLink}}<a class="other" id="email-code-link" href="{{.CodeLink}}">{{.CodeWords}}</a>{{end}}
  <div id="not-loaded" hidden>
    <p role="alert">{{.W.NotLoaded}}</p>
    <button class="go" type="button" id="try-again">{{.W.TryAgain}}</button>
  </div>
  <script
    src="https://{{.FrontendAPI}}/npm/@clerk/clerk-js@{{.ScriptVersion}}/dist/clerk.browser.js"
    data-clerk-publishable-key="{{.PublishableKey}}"
    crossorigin="anonymous"
    async></script>
  <script
    src="https://{{.FrontendAPI}}/npm/@clerk/ui@{{.UIVersion}}/dist/ui.browser.js"
    crossorigin="anonymous"
    async></script>
  <script nonce="{{.Nonce}}">
    (async function () {
      var box = document.getElementById("sign-in");
      // Never a blank page: when the form can't load or mounts nothing to
      // sign in with, the person reads why and can load it again.
      function notLoaded() {
        box.hidden = true;
        document.getElementById("not-loaded").hidden = false;
      }
      document.getElementById("try-again").addEventListener("click", function () { window.location.reload(); });
      try {
        var waited = 0;
        while ((typeof window.Clerk === "undefined" || typeof window.__internal_ClerkUICtor === "undefined") && waited < 15000) {
          await new Promise(function (r) { setTimeout(r, 50); });
          waited += 50;
        }
        if (typeof window.Clerk === "undefined" || typeof window.__internal_ClerkUICtor === "undefined") return notLoaded();
        var done = {{.Done}};
        // The provider is told this page is its sign-in, for sign-up too (a sign-in URL of this site and no sign-up
        // URL), and that every sign-in ends at done: its sign-up step's "Sign in" link then stays here, and no step
        // of its own ends on its after-sign-in URL, the site's home, where the app's request is lost (16 Dec).
        await window.Clerk.load({
          publishableKey: {{.PublishableKey}}, ui: { ClerkUI: window.__internal_ClerkUICtor },
          signInUrl: window.location.pathname + window.location.search,
          signInForceRedirectUrl: done, signUpForceRedirectUrl: done
        });
        // A provider session left in this browser is never used: the person
        // signs in here. It's signed out where the page stands: with no
        // callback the provider sends the browser to its after-sign-out
        // page, the site's home, and the app's request is lost.
        if (window.Clerk.session) await window.Clerk.signOut(function () {});
        var hint = {{.Hint}};
        window.Clerk.mountSignIn(box, {
          withSignUp: true,
          forceRedirectUrl: done,
          signUpForceRedirectUrl: done,
          initialValues: hint ? { emailAddress: hint } : undefined
        });
        setTimeout(function () { if (!box.querySelector("button, input")) notLoaded(); }, 10000);
      } catch (e) {
        notLoaded();
      }
    })();
  </script>
  {{else if .Accounts}}
  <p>{{.W.Choose}}</p>
  {{range .Accounts}}
  <form method="post" action="/sign-in/app">
    <input type="hidden" name="request" value="{{$.Request}}">
    <input type="hidden" name="ui_locales" value="{{$.Lang}}">
    <input type="hidden" name="account" value="{{.TenantID}}">
    <button class="go" type="submit" name="answer" value="continue">{{.Name}}</button>
  </form>
  {{end}}
  <form method="post" action="/sign-in/app">
    <input type="hidden" name="request" value="{{.Request}}">
    <input type="hidden" name="ui_locales" value="{{.Lang}}">
    <button class="no" type="submit" name="answer" value="cancel">{{.W.Cancel}}</button>
  </form>
  {{else}}
  <form method="post" action="/sign-in/app">
    <input type="hidden" name="request" value="{{.Request}}">
    <input type="hidden" name="ui_locales" value="{{.Lang}}">
    <button class="go" type="submit" name="answer" value="continue">{{.W.ContinueAs .Email}}</button>
  </form>
  <a class="other" href="{{.Other}}">{{.W.OtherAccount}}</a>
  <form method="post" action="/sign-in/app">
    <input type="hidden" name="request" value="{{.Request}}">
    <input type="hidden" name="ui_locales" value="{{.Lang}}">
    <button class="no" type="submit" name="answer" value="cancel">{{.W.Cancel}}</button>
  </form>
  {{end}}
</main>
</body>
</html>
`))
