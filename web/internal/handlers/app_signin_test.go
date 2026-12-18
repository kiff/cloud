package handlers

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/auth"
	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/words"
)

const appReq = "rq_0123456789abcdefABCDEF"

// appAPI is apps/api's appsignin as the page sees it: approve and deny answer
// with status and body, and count their calls and requests.
type appAPI struct {
	approves, denies, fails atomic.Int32
	status                  int
	body                    string
	// failTo is where closing a request sends the sheet; empty, the app's.
	failTo          string
	bearer, request atomic.Value
}

func newAppAPI(t *testing.T, status int, body string) (*appAPI, *apiclient.Client) {
	t.Helper()
	a := &appAPI{status: status, body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Request string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		a.request.Store(in.Request)
		a.bearer.Store(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		switch r.URL.Path {
		case "/v1/auth/app/approve":
			a.approves.Add(1)
		case "/v1/auth/app/deny":
			a.denies.Add(1)
		case "/v1/auth/app/fail":
			// The API closes the request with the app's own state, unless it's
			// spent or the API itself is failing.
			a.fails.Add(1)
			if a.status == http.StatusGone || a.status >= 500 {
				w.WriteHeader(a.status)
				return
			}
			to := "dev.kiff.tafs:/oauth?error=server_error&state=s1"
			if a.failTo != "" {
				to = a.failTo
			}
			_, _ = w.Write([]byte(`{"redirect_to":"` + to + `"}`))
			return
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(srv.Close)
	c, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return a, c
}

// script is a sign-in provider with a browser script.
type script struct{ auth.Provider }

func (script) FrontendAPI() string    { return "clerk.example.test" }
func (script) PublishableKey() string { return "pk_test_x" }

// appSignIn is the page on a mux, with sessions, the API, and the provider.
func appSignIn(t *testing.T, api *apiclient.Client, provider auth.Provider, now time.Time) (*http.ServeMux, *session.Manager) {
	t.Helper()
	sessions := testSessions(t)
	h := NewAppSignInHandler(true, api, sessions, nil, provider, nil)
	h.now = func() time.Time { return now }
	mux := http.NewServeMux()
	h.Register(mux)
	return mux, sessions
}

// signedInAs adds Ana's KIFF session cookie to r.
func signedInAs(t *testing.T, sessions *session.Manager, r *http.Request) *http.Request {
	t.Helper()
	return signedInWith(t, sessions, r, "ana@example.com")
}

// signedInWith adds a KIFF session for email to r, signed in the ordinary way.
func signedInWith(t *testing.T, sessions *session.Manager, r *http.Request, email string) *http.Request {
	t.Helper()
	return withSessionCookie(t, sessions, r, session.Session{Subject: "u_ana", Email: email, Bearer: "tok_ana", ExpiresAt: time.Now().Add(time.Hour)})
}

// signedInForRequest adds Ana's session as the form's sign-in for request mints it.
func signedInForRequest(t *testing.T, sessions *session.Manager, r *http.Request, request string) *http.Request {
	t.Helper()
	return withSessionCookie(t, sessions, r, session.Session{Subject: "u_ana", Email: "ana@example.com", Bearer: "tok_ana",
		ExpiresAt: time.Now().Add(time.Hour), SignedInFor: request})
}

func withSessionCookie(t *testing.T, sessions *session.Manager, r *http.Request, s session.Session) *http.Request {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := sessions.Issue(rec, s); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		r.AddCookie(c)
	}
	return r
}

// formMark is the mark the form leaves for request, sealed by sessions.
func formMark(sessions *session.Manager, request string, at time.Time) *http.Cookie {
	return &http.Cookie{Name: appSignInCookie, Value: sessions.Seal(appSignInSeal, request+"."+strconv.FormatInt(at.Unix(), 10))}
}

func serve(mux *http.ServeMux, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func markOf(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == appSignInCookie {
			return c
		}
	}
	return nil
}

var noon = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func TestAppSignIn_NoSessionShowsTheFormInTheAppsLanguageAndMarksIt(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	rec := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq+"&ui_locales=de&login_hint=ana%40example.com", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`<html lang="de">`, "mountSignIn", "withSignUp: true", `"ana@example.com"`, "clerk.example.test", "if (window.Clerk.session) await window.Clerk.signOut(function () {})"} {
		if !strings.Contains(body, want) {
			t.Errorf("the form misses %q", want)
		}
	}
	// Once signed in, the callback mints KIFF's session and comes back here, in the app's language.
	back := "/sign-in/callback?next=" + url.QueryEscape("/sign-in/app?request="+appReq+"&ui_locales=de")
	if !strings.Contains(body, strings.ReplaceAll(back, "&", `&`)) {
		t.Errorf("the form doesn't come back to this request through the callback:\n%s", body)
	}
	mark := markOf(rec)
	if mark == nil {
		t.Fatal("no mark")
	}
	opened, sealed := sessions.Open(appSignInSeal, mark.Value)
	if !sealed || opened != appReq+"."+strconv.FormatInt(noon.Unix(), 10) || strings.Contains(mark.Value, appReq) || !mark.HttpOnly || mark.Path != "/sign-in/app" || mark.SameSite != http.SameSiteLaxMode {
		t.Fatalf("the form's mark = %+v", mark)
	}
	if api.approves.Load()+api.denies.Load() != 0 {
		t.Errorf("showing the form answered the request")
	}
}

func TestAppSignIn_TheHintIsTextNeverMarkup(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	rec := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq+"&login_hint="+url.QueryEscape(`"</script><script>alert(1)</script>`), nil))
	if strings.Contains(rec.Body.String(), "<script>alert(1)") {
		t.Fatalf("the hint was written as markup:\n%s", rec.Body.String())
	}
}

func TestAppSignIn_WithNoProviderScriptTheFormIsSignIns(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, nil, noon)
	rec := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/sign-in?next="+url.QueryEscape("/sign-in/app?request="+appReq) {
		t.Fatalf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if markOf(rec) == nil {
		t.Fatal("no mark for the form")
	}
}

func TestAppSignIn_BackFromTheFormAnswersOnceAndSendsTheSheetToTheApp(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c1&state=s1"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	r := signedInForRequest(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil), appReq)
	r.AddCookie(formMark(sessions, appReq, noon.Add(-2*time.Minute)))
	rec := serve(mux, r)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "dev.kiff.tafs:/oauth?code=c1&state=s1" {
		t.Fatalf("got %d → %q", rec.Code, rec.Header().Get("Location"))
	}
	if api.approves.Load() != 1 || api.request.Load() != appReq || api.bearer.Load() != "tok_ana" {
		t.Errorf("approve: %d calls, request %v, bearer %v", api.approves.Load(), api.request.Load(), api.bearer.Load())
	}
	// Used once: the mark is cleared.
	if m := markOf(rec); m == nil || m.MaxAge >= 0 {
		t.Errorf("the mark wasn't cleared: %+v", m)
	}
}

func TestAppSignIn_ASessionWithoutThisRequestsMarkIsAskedNeverApproved(t *testing.T) {
	t.Parallel()
	elsewhere, _ := session.NewManager([]byte(strings.Repeat("z", 32)))
	for name, mark := range map[string]func(*session.Manager) *http.Cookie{
		"no mark": func(*session.Manager) *http.Cookie { return nil },
		"another request": func(m *session.Manager) *http.Cookie {
			return formMark(m, "rq_other0123456789abcdef", noon.Add(-time.Minute))
		},
		"shown too long ago":  func(m *session.Manager) *http.Cookie { return formMark(m, appReq, noon.Add(-appSignInFormTTL)) },
		"shown in the future": func(m *session.Manager) *http.Cookie { return formMark(m, appReq, noon.Add(time.Minute)) },
		"the bare value": func(*session.Manager) *http.Cookie {
			return &http.Cookie{Name: appSignInCookie, Value: appReq + "." + strconv.FormatInt(noon.Unix(), 10)}
		},
		"sealed elsewhere": func(*session.Manager) *http.Cookie { return formMark(elsewhere, appReq, noon.Add(-time.Minute)) },
		"sealed for another purpose": func(m *session.Manager) *http.Cookie {
			return &http.Cookie{Name: appSignInCookie, Value: m.Seal("flash", appReq+"."+strconv.FormatInt(noon.Unix(), 10))}
		},
		"a mark with no time": func(m *session.Manager) *http.Cookie {
			return &http.Cookie{Name: appSignInCookie, Value: m.Seal(appSignInSeal, appReq+".x")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
			mux, sessions := appSignIn(t, client, script{}, noon)
			// Signed in for this request: the mark alone decides here.
			r := signedInForRequest(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil), appReq)
			if c := mark(sessions); c != nil {
				r.AddCookie(c)
			}
			rec := serve(mux, r)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, want := range []string{"Continue as ana@example.com", "Use another account", "Cancel", `value="` + appReq + `"`,
				`href="/sign-out?next=` + url.QueryEscape("/sign-in/app?request="+appReq) + `"`} {
				if !strings.Contains(body, want) {
					t.Errorf("the page misses %q", want)
				}
			}
			if strings.Contains(body, "mountSignIn") {
				t.Errorf("a signed-in person was shown the form")
			}
			if api.approves.Load() != 0 {
				t.Errorf("approved without the person's tap")
			}
		})
	}
}

func appPost(t *testing.T, mux *http.ServeMux, sessions *session.Manager, form string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/sign-in/app", strings.NewReader(form))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if sessions != nil {
		r = signedInAs(t, sessions, r)
	}
	return serve(mux, r)
}

// appPostHeld is appPost from the browser the app's request was opened in:
// it opened the page for appReq first, which marked it as holding it.
func appPostHeld(t *testing.T, mux *http.ServeMux, sessions *session.Manager, form string) *httptest.ResponseRecorder {
	t.Helper()
	open := serve(mux, signedInAs(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)))
	r := httptest.NewRequest(http.MethodPost, "/sign-in/app", strings.NewReader(form))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = signedInAs(t, sessions, r)
	for _, c := range open.Result().Cookies() {
		if c.Name == appSignInHeldCookie {
			r.AddCookie(c)
		}
	}
	return serve(mux, r)
}

func TestAppSignIn_ContinueApprovesAndCancelDenies(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c2&state=s2"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "dev.kiff.tafs:/oauth?code=c2&state=s2" || api.approves.Load() != 1 {
		t.Fatalf("continue: %d → %q, %d approves", rec.Code, rec.Header().Get("Location"), api.approves.Load())
	}

	api, client = newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?error=access_denied&state=s3"}`)
	mux, sessions = appSignIn(t, client, script{}, noon)
	rec = appPost(t, mux, sessions, "request="+appReq+"&answer=cancel")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "dev.kiff.tafs:/oauth?error=access_denied&state=s3" || api.denies.Load() != 1 || api.approves.Load() != 0 {
		t.Fatalf("cancel: %d → %q, %d denies, %d approves", rec.Code, rec.Header().Get("Location"), api.denies.Load(), api.approves.Load())
	}
}

func TestAppSignIn_NeverSendsTheSheetAnywhereButTheApp(t *testing.T) {
	t.Parallel()
	for _, to := range []string{"https://evil.example/oauth?code=c", "dev.kiff.tafs:/other?code=c", "dev.kiff.tafs:/oauth", "javascript:alert(1)"} {
		_, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"`+to+`"}`)
		mux, sessions := appSignIn(t, client, script{}, noon)
		rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue")
		if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" {
			t.Errorf("%s: %d → %q", to, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestAppSignIn_AnOlderSignInSignsInAgainAndComesBack(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusForbidden, `{"error":"reauth_required"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue&ui_locales=fr")
	want := "/sign-out?next=" + url.QueryEscape("/sign-in/app?request="+appReq+"&ui_locales=fr")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
		t.Fatalf("got %d → %q, want %q", rec.Code, rec.Header().Get("Location"), want)
	}
}

func TestAppSignIn_SaysWhenItCantGoOn(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status int
		body   string
		code   int
		says   string
	}{
		{http.StatusGone, `{"error":"this sign-in has expired; start again from the app"}`, http.StatusGone, "This sign-in has expired. Start again from the app."},
		{http.StatusInternalServerError, `{}`, http.StatusBadGateway, "We couldn’t sign you in just now. Start again from the app."},
		{http.StatusNotFound, `404 page not found`, http.StatusNotFound, ""},
		// A refusal is the failed page with the API's own status, never a 502.
		{http.StatusConflict, `{"error":"tenant_required","message":"you belong to more than one account"}`, http.StatusConflict, "We couldn’t sign you in just now."},
		{http.StatusForbidden, `{"error":"membership_suspended"}`, http.StatusForbidden, "We couldn’t sign you in just now."},
	}
	for _, c := range cases {
		api, client := newAppAPI(t, c.status, c.body)
		mux, sessions := appSignIn(t, client, script{}, noon)
		// A page that only knows the request's id never closes it.
		if rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue"); api.fails.Load() != 0 ||
			!strings.Contains(rec.Body.String(), `href="dev.kiff.tafs:/oauth?error=access_denied"`) {
			t.Errorf("API %d, a browser not holding the request: %d closes, %q", c.status, api.fails.Load(), rec.Body.String())
		}
		rec := appPostHeld(t, mux, sessions, "request="+appReq+"&answer=continue")
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.says) || rec.Header().Get("Location") != "" {
			t.Errorf("API %d: got %d, %q", c.status, rec.Code, rec.Body.String())
		}
		// "Back to the app" carries the app's own state once the API closed
		// the request; a spent request or a failing API gets the plain way back.
		back := `href="dev.kiff.tafs:/oauth?error=server_error&amp;state=s1"`
		if c.status == http.StatusGone || c.status >= 500 {
			back = `href="dev.kiff.tafs:/oauth?error=access_denied"`
		}
		if c.status != http.StatusNotFound && !strings.Contains(rec.Body.String(), back) {
			t.Errorf("API %d: Back to the app isn't %s in %q", c.status, back, rec.Body.String())
		}
	}
}

func TestAppSignIn_RefusesAnythingButARequestID(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, "{}")
	mux, sessions := appSignIn(t, client, script{}, noon)
	for _, req := range []string{"", "short", strings.Repeat("a", 129), "rq_0123456789abcdef/../x", "rq_0123456789abcdef<b>"} {
		rec := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+url.QueryEscape(req), nil))
		if rec.Code != http.StatusBadRequest || markOf(rec) != nil {
			t.Errorf("GET %q: %d, mark %v", req, rec.Code, markOf(rec))
		}
		if rec := appPost(t, mux, sessions, "answer=continue&request="+url.QueryEscape(req)); rec.Code != http.StatusBadRequest {
			t.Errorf("POST %q: %d", req, rec.Code)
		}
	}
	if api.approves.Load()+api.denies.Load() != 0 {
		t.Error("a malformed request reached the API")
	}
}

func TestAppSignIn_APostWithNoSessionGoesBackToTheForm(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	rec := appPost(t, mux, nil, "request="+appReq+"&answer=continue")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sign-in/app?request="+appReq || api.approves.Load() != 0 {
		t.Fatalf("got %d → %q, %d approves", rec.Code, rec.Header().Get("Location"), api.approves.Load())
	}
}

func TestAppSignIn_AnUnknownLanguageIsEnglish(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	rec := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq+"&ui_locales=ja", nil))
	if !strings.Contains(rec.Body.String(), `<html lang="en">`) || !strings.Contains(rec.Body.String(), "Sign in to tafs") {
		t.Fatalf("not English:\n%s", rec.Body.String())
	}
}

func TestAppSignIn_OffSaysSoAndDoesNothing(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
	sessions := testSessions(t)
	mux := http.NewServeMux()
	NewAppSignInHandler(false, client, sessions, nil, script{}, nil).Register(mux)
	marked := signedInAs(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
	marked.AddCookie(formMark(sessions, appReq, time.Now()))
	for _, r := range []*http.Request{marked, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)} {
		rec := serve(mux, r)
		body := rec.Body.String()
		if rec.Code != http.StatusNotFound || !strings.Contains(body, "Signing in inside the app isn’t on yet.") || markOf(rec) != nil || strings.Contains(body, "mountSignIn") {
			t.Errorf("GET off: %d, mark %v:\n%s", rec.Code, markOf(rec), body)
		}
	}
	if rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue"); rec.Code != http.StatusNotFound {
		t.Errorf("POST off: %d", rec.Code)
	}
	if api.approves.Load()+api.denies.Load() != 0 {
		t.Error("off, the page reached the API")
	}
}

func TestAppSignIn_IsNeverFramedAndRunsOnlyItsOwnAndThePinnedScript(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, sessions := appSignIn(t, client, script{}, noon)
	form := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
	asked := serve(mux, signedInAs(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)))
	for name, rec := range map[string]*httptest.ResponseRecorder{"form": form, "continue as": asked} {
		csp := rec.Header().Get("Content-Security-Policy")
		if rec.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s can be framed: %q", name, csp)
		}
		for _, want := range []string{"default-src 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP misses %q", name, want)
			}
		}
		// Forms go to this site, or by the answer's redirect to the app's
		// own scheme or tafs on the web: exactly those, nothing wider (K5:
		// "Continue as" was held at form-action 'self').
		_, formAction, _ := strings.Cut(csp, "form-action ")
		formAction, _, _ = strings.Cut(formAction, ";")
		if formAction != "'self' dev.kiff.tafs: https://tafs.kiff.dev" {
			t.Errorf("%s: form-action is %q, not the site, the app's scheme and tafs on the web", name, formAction)
		}
		scriptSrc, _, _ := strings.Cut(strings.SplitN(csp, "script-src", 2)[1], ";")
		if strings.Contains(scriptSrc, "unsafe-inline") || strings.Contains(scriptSrc, "unsafe-eval") {
			t.Errorf("%s: script-src lets any inline script run: %q", name, scriptSrc)
		}
	}
	body, csp := form.Body.String(), form.Header().Get("Content-Security-Policy")
	nonce, _, _ := strings.Cut(strings.SplitN(csp, "'nonce-", 2)[1], "'")
	if !strings.Contains(body, `<script nonce="`+nonce+`">`) {
		t.Errorf("the page's own script doesn't carry the CSP's nonce")
	}
	if !strings.Contains(body, "/npm/@clerk/clerk-js@"+providerScriptVersion+"/dist/clerk.browser.js") || strings.Contains(body, "@latest") {
		t.Errorf("the provider's script isn't the pinned version")
	}
	if !strings.Contains(body, "/npm/@clerk/ui@"+providerUIVersion+"/dist/ui.browser.js") {
		t.Errorf("the provider's UI script isn't loaded at the pinned version")
	}
	if !strings.Contains(csp, "script-src 'self' 'nonce-"+nonce+"' https://clerk.example.test ") {
		t.Errorf("script-src: %q", csp)
	}
	again := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
	if strings.Contains(again.Header().Get("Content-Security-Policy"), nonce) {
		t.Error("the nonce is reused")
	}
}

func TestAppSignIn_AnEmailWithMarkupIsText(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, sessions := appSignIn(t, client, script{}, noon)
	email := `"><script>alert(1)</script><b>x</b>@example.com`
	rec := serve(mux, signedInWith(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil), email))
	body := rec.Body.String()
	if strings.Contains(body, "<script>alert(1)") || strings.Contains(body, "<b>x</b>") || !strings.Contains(body, "&lt;b&gt;x&lt;/b&gt;@example.com") {
		t.Fatalf("the email was written as markup:\n%s", body)
	}
}

func TestAppSignIn_NoGETAnswersWithoutTheFormsMark(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	for _, q := range []string{"&answer=continue", "&answer=cancel", "&signed_in=1"} {
		serve(mux, signedInAs(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq+q, nil)))
	}
	if api.approves.Load()+api.denies.Load() != 0 {
		t.Fatalf("a GET answered the request: %d approves, %d denies", api.approves.Load(), api.denies.Load())
	}
}

// The sequence: another app's authorize opens the form (the mark is set), the person closes it, signs in to
// KIFF the ordinary way, and the app opens the page again. The mark is there and the sign-in is fresh, but it wasn't
// made for this request: the person is asked, never approved for.
func TestAppSignIn_AStaleMarkAndAnOrdinarySignInAreAskedNeverApproved(t *testing.T) {
	t.Parallel()
	for name, signedIn := range map[string]func(*testing.T, *session.Manager, *http.Request) *http.Request{
		"signed in the ordinary way": func(t *testing.T, m *session.Manager, r *http.Request) *http.Request { return signedInAs(t, m, r) },
		"signed in for another request": func(t *testing.T, m *session.Manager, r *http.Request) *http.Request {
			return signedInForRequest(t, m, r, "rq_other0123456789abcdef")
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
			mux, sessions := appSignIn(t, client, script{}, noon)
			// 1–2: the form for the request, shown with no session: its mark.
			form := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
			mark := markOf(form)
			if mark == nil {
				t.Fatal("no mark")
			}
			// 3–4: a sign-in made elsewhere, then the page again with the mark.
			r := signedIn(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil))
			r.AddCookie(mark)
			rec := serve(mux, r)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Continue as ana@example.com") || api.approves.Load() != 0 {
				t.Fatalf("approved without a tap: %d, %d approves", rec.Code, api.approves.Load())
			}
		})
	}
}

// The sign-in that comes back to the page is stamped with its request; any other is not.
func TestAppSignIn_ASignInIsForTheRequestItsNextNames(t *testing.T) {
	t.Parallel()
	for next, want := range map[string]string{
		"/sign-in/app?request=" + appReq:                     appReq,
		"/sign-in/app?request=" + appReq + "&ui_locales=de":  appReq,
		"/sign-in/app?request=short":                         "",
		"/dashboard":                                         "",
		"/sign-in/appx?request=" + appReq:                    "",
		"https://evil.example/sign-in/app?request=" + appReq: "",
		"//evil.example/sign-in/app?request=" + appReq:       "",
		"": "",
	} {
		if got := appSignInRequestOf(next); got != want {
			t.Errorf("%q: %q, want %q", next, got, want)
		}
	}
}

func TestAppSignIn_OffAtTheAPISaysSo(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusNotFound, "404 page not found")
	mux, sessions := appSignIn(t, client, script{}, noon)
	rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Signing in inside the app isn’t on yet.") {
		t.Fatalf("got %d:\n%s", rec.Code, rec.Body.String())
	}
}

func TestAppSignIn_APostFromAnotherSiteIsRefused(t *testing.T) {
	t.Parallel()
	api, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"dev.kiff.tafs:/oauth?code=c&state=s"}`)
	mux, sessions := appSignIn(t, client, script{}, noon)
	for name, h := range map[string][2]string{
		"cross-site":     {"Sec-Fetch-Site", "cross-site"},
		"same-site":      {"Sec-Fetch-Site", "same-site"},
		"another origin": {"Origin", "https://evil.example"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/sign-in/app", strings.NewReader("request="+appReq+"&answer=continue"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set(h[0], h[1])
		if rec := serve(mux, signedInAs(t, sessions, r)); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if api.approves.Load() != 0 {
		t.Fatal("a POST from another site approved")
	}
	ok := httptest.NewRequest(http.MethodPost, "/sign-in/app", strings.NewReader("request="+appReq+"&answer=continue"))
	ok.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ok.Header.Set("Sec-Fetch-Site", "same-origin")
	if rec := serve(mux, signedInAs(t, sessions, ok)); rec.Code != http.StatusSeeOther || api.approves.Load() != 1 {
		t.Fatalf("this page's own POST: %d", rec.Code)
	}
}

// A nonce html/template never rewrites: URL-safe base64, so the page's script tag carries it as the CSP names it.
func TestAppSignIn_NoncesAreURLSafe(t *testing.T) {
	t.Parallel()
	for i := 0; i < 500; i++ {
		if n := newNonce(); len(n) != 22 || strings.ContainsAny(n, "+/=") {
			t.Fatalf("nonce %q", n)
		}
	}
}

// The provider's core script has no components since its version 6: the form
// must load the UI script and hand it to load, or mountSignIn throws and the
// page shows nothing to sign in with (K5, 21 Nov). And whatever fails, the
// person reads why and can try again, in the app's language.
func TestAppSignIn_TheFormLoadsTheProvidersUIAndNeverShowsABlankPage(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl"} {
		body := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq+"&ui_locales="+lang, nil)).Body.String()
		w := words.AppSignInIn(lang)
		if w.NotLoaded == "" || w.TryAgain == "" {
			t.Fatalf("%s has no words for a form that didn't load", lang)
		}
		for _, want := range []string{
			"/dist/ui.browser.js",
			"window.__internal_ClerkUICtor",
			"ui: { ClerkUI: window.__internal_ClerkUICtor }",
			`<div id="not-loaded" hidden>`,
			html.EscapeString(w.NotLoaded),
			html.EscapeString(w.TryAgain),
			"catch (e)",
			`box.querySelector("button, input")`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the form misses %q", lang, want)
			}
		}
	}
}

// The page's styles never reach into the provider's form: it draws inside
// #sign-in, so a bare element rule (button, input, form, p, a, label) would
// reshape its fields. A full-width "button" rule put the show-password
// button over the password field (K5, 21 Nov).
func TestAppSignIn_ThePagesStylesStayOutOfTheProvidersForm(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	body := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)).Body.String()
	_, css, _ := strings.Cut(body, "<style>")
	css, _, _ = strings.Cut(css, "</style>")
	for _, rule := range strings.Split(css, "}") {
		sel, _, ok := strings.Cut(rule, "{")
		if !ok {
			continue
		}
		if i := strings.LastIndex(sel, "*/"); i >= 0 {
			sel = sel[i+2:]
		}
		for _, one := range strings.Split(sel, ",") {
			one = strings.TrimSpace(one)
			for _, bare := range []string{"button", "input", "form", "p", "a", "label", "div", "span"} {
				if one == bare || strings.HasPrefix(one, bare+".") || strings.HasPrefix(one, bare+" ") || strings.HasPrefix(one, bare+":") || strings.HasPrefix(one, bare+"[") {
					t.Errorf("the selector %q reaches into the provider's form", one)
				}
			}
		}
	}
}

// A page that stops (expired, failed, off) is never a dead end: it carries a
// button back to the app, through the app's own redirect, in its language.
func TestAppSignIn_AStoppedPageHasAButtonBackToTheApp(t *testing.T) {
	t.Parallel()
	for _, api := range []struct {
		status int
		body   string
	}{
		{http.StatusGone, `{"error":"this sign-in has expired; start again from the app"}`},
		{http.StatusInternalServerError, `{}`},
		{http.StatusNotFound, `404 page not found`},
	} {
		for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl"} {
			_, client := newAppAPI(t, api.status, api.body)
			mux, sessions := appSignIn(t, client, script{}, noon)
			body := appPost(t, mux, sessions, "request="+appReq+"&answer=continue&ui_locales="+lang).Body.String()
			w := words.AppSignInIn(lang)
			if w.BackToApp == "" {
				t.Fatalf("%s has no words for going back to the app", lang)
			}
			if !strings.Contains(body, `<a class="other" href="`+string(appBackToApp)+`">`+html.EscapeString(w.BackToApp)+`</a>`) {
				t.Errorf("API %d, %s: the stopped page has no way back to the app", api.status, lang)
			}
		}
	}
	// Never on the form: there, the provider's buttons do it.
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	if form := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)).Body.String(); strings.Contains(form, string(appBackToApp)) {
		t.Error("the form shows the stopped page's button")
	}
}

// An approval in the person's own browser on Windows or Linux is a page that says they're signed in, in the app's
// language, and opens the app's own redirect itself, with a link to it if the app didn't open: a bare redirect hands the
// address to the app and leaves that browser saying nothing. A system sign-in sheet (a phone's, a tablet's, the Mac's)
// closes on the redirect, so it gets the redirect, as a cancel does anywhere.
func TestAppSignIn_AComputersBrowserIsToldItsSignedInAndOpensTheApp(t *testing.T) {
	t.Parallel()
	const to = "dev.kiff.tafs:/oauth?code=c9&state=s9"
	post := func(ua, answer, lang string) *httptest.ResponseRecorder {
		_, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"`+to+`"}`)
		mux, sessions := appSignIn(t, client, script{}, noon)
		r := httptest.NewRequest(http.MethodPost, "/sign-in/app", strings.NewReader("request="+appReq+"&answer="+answer+"&ui_locales="+lang))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("User-Agent", ua)
		return serve(mux, signedInAs(t, sessions, r))
	}
	computers := map[string]string{
		"windows": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"linux":   "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
	}
	for name, ua := range computers {
		rec := post(ua, "continue", "en")
		body := rec.Body.String()
		if rec.Code != http.StatusOK || rec.Header().Get("Location") != "" {
			t.Fatalf("%s: %d → %q", name, rec.Code, rec.Header().Get("Location"))
		}
		for _, want := range []string{
			"You’re signed in. You can go back to tafs.",
			`id="open-app" href="dev.kiff.tafs:/oauth?code=c9&amp;state=s9">Open tafs</a>`,
			"You can close this tab.",
			`window.location.replace(document.getElementById("open-app").href)`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page lacks %q:\n%s", name, want, body)
			}
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: headers %v", name, rec.Header())
		}
		// The page's script runs by its nonce, under the same policy as the rest of the page.
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "'nonce-") || !strings.Contains(body, `<script nonce="`) {
			t.Errorf("%s: the script runs without its nonce: %q", name, csp)
		}
	}
	// In the app's language.
	if body := post(computers["windows"], "continue", "fr").Body.String(); !strings.Contains(body, "Vous êtes connecté. Vous pouvez revenir à tafs.") || !strings.Contains(body, ">Ouvrir tafs</a>") {
		t.Errorf("fr: %s", body)
	}
	// A system sign-in sheet (a phone's, a tablet's, ChromeOS's Android app's, the Mac's, an iPad's that says it's a
	// Mac), or a browser that says nothing, gets the redirect.
	for name, ua := range map[string]string{
		"mac":        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15",
		"ipad":       "Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
		"chromebook": "Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"android":    "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
		"iphone":     "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
		"tablet":     "Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"none":       "",
	} {
		if rec := post(ua, "continue", "en"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != to {
			t.Errorf("%s: %d → %q", name, rec.Code, rec.Header().Get("Location"))
		}
	}
	// A cancel is never "signed in", on a computer too.
	if rec := post(computers["windows"], "cancel", "en"); rec.Code != http.StatusSeeOther || strings.Contains(rec.Body.String(), "signed in.") {
		t.Errorf("cancel: %d %s", rec.Code, rec.Body.String())
	}
}

// Invariant: a provider session left in the browser is signed out where the page stands, so the app's request stays
// on screen. With no callback, the provider's signOut sends the browser to its after-sign-out page, the site's home:
// a first sign-in from a computer's browser (30 Nov) landed there, signed in from it, and ended on the dashboard with the
// app's request lost. The same line is on the code page, which finishes the app's sign-in too.
func TestAppSignIn_ALeftoverProviderSessionIsSignedOutWhereThePageStands(t *testing.T) {
	t.Parallel()
	_, client := newAppAPI(t, http.StatusOK, "{}")
	mux, _ := appSignIn(t, client, script{}, noon)
	form := serve(mux, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil)).Body.String()

	api, codeMux, _ := codeRig(t, true, script{})
	next := "/sign-in/app?request=" + appReq
	asked := serve(codeMux, codePost(codeSignInPath, url.Values{"email": {"on@example.com"}, "next": {next}}))
	finish := serve(codeMux, codePost(codeSignInPath+"/verify", url.Values{"code": {"123456"}, "next": {next}}, flowCookie(asked))).Body.String()
	if len(api.verifys) != 1 {
		t.Fatalf("the code page didn't finish: %d checks", len(api.verifys))
	}
	for name, body := range map[string]string{"the app's form": form, "the code page": finish} {
		if !strings.Contains(body, "if (window.Clerk.session) await window.Clerk.signOut(function () {});") {
			t.Errorf("%s doesn't sign a leftover session out where it stands", name)
		}
		if strings.Contains(body, "signOut()") || strings.Contains(body, "redirectUrl") {
			t.Errorf("%s has a sign-out that leaves the page", name)
		}
	}
}

// A person in more than one live account chooses one in the browser tab: the
// page lists their live accounts by name, never one being deleted, and the
// approve names the chosen one for the API to check.
func TestAppSignIn_AskWhichAccount(t *testing.T) {
	t.Parallel()
	var approvedFor atomic.Value
	approvedFor.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/me/memberships":
			if r.Header.Get("Kiff-Tenant") != "" {
				t.Errorf("the accounts were read for an account: %q", r.Header.Get("Kiff-Tenant"))
			}
			_, _ = w.Write([]byte(`{"memberships":[
				{"tenant_id":"t_home","account":"Ana's shop","role":"admin","status":"active"},
				{"tenant_id":"t_team","account":"The team","role":"approver","status":"active"},
				{"tenant_id":"t_trial","account":"Old trial","role":"admin","status":"active","deleting":true},
				{"tenant_id":"t_off","account":"Suspended","role":"viewer","status":"suspended"},
				{"tenant_id":"t <b>","account":"Odd id","role":"viewer","status":"active"}]}`))
		case "/v1/auth/app/approve":
			tenant := r.Header.Get("Kiff-Tenant")
			if tenant == "" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"tenant_required"}`))
				return
			}
			approvedFor.Store(tenant)
			_, _ = w.Write([]byte(`{"redirect_to":"dev.kiff.tafs:/oauth?code=c9&state=s9"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	client, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mux, sessions := appSignIn(t, client, script{}, noon)

	rec := appPostHeld(t, mux, sessions, "request="+appReq+"&answer=continue")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "You belong to more than one account.") {
		t.Fatalf("the choice: %d %q", rec.Code, body)
	}
	for _, want := range []string{`value="t_home"`, `Ana&#39;s shop`, `value="t_team"`, `The team`} {
		if !strings.Contains(body, want) {
			t.Errorf("the choice lacks %s", want)
		}
	}
	for _, never := range []string{"t_trial", "Old trial", "t_off", "Suspended", "Odd id"} {
		if strings.Contains(body, never) {
			t.Errorf("the choice offers %s", never)
		}
	}
	if approvedFor.Load() != "" {
		t.Fatalf("approved before a choice: %v", approvedFor.Load())
	}

	rec = appPost(t, mux, sessions, "request="+appReq+"&answer=continue&account=t_team")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "dev.kiff.tafs:/oauth?code=c9&state=s9" || approvedFor.Load() != "t_team" {
		t.Fatalf("chose t_team: %d → %q, approved for %v", rec.Code, rec.Header().Get("Location"), approvedFor.Load())
	}
	// An account id that isn't shaped like one is never sent on.
	approvedFor.Store("")
	if rec := appPost(t, mux, sessions, "request="+appReq+"&answer=continue&account=t+%3Cb%3E"); rec.Code != http.StatusBadRequest || approvedFor.Load() != "" {
		t.Fatalf("an odd account: %d, approved for %v", rec.Code, approvedFor.Load())
	}
}
