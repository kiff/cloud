package appsignin_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appsignin"
	"github.com/kiff/cloud/api/internal/auth"
)

const page = "https://app.kiff.test/sign-in/app"

var verifier = strings.Repeat("v", 43) + "-._~0123456789"

func challenge(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type fixture struct {
	t   *testing.T
	h   *appsignin.Handler
	mux *http.ServeMux
	now time.Time
}

func newFixture(t *testing.T, on bool) *fixture {
	f := &fixture{t: t, now: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
	f.h = appsignin.New(on, page, appsignin.WithClock(func() time.Time { return f.now }))
	f.mux = http.NewServeMux()
	f.h.RegisterAuthenticated(f.mux)
	f.h.RegisterPerson(f.mux)
	return f
}

func authorizeQuery(over map[string]string) url.Values {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {appsignin.ClientID},
		"redirect_uri":          {appsignin.RedirectURI},
		"code_challenge":        {challenge(verifier)},
		"code_challenge_method": {"S256"},
		"state":                 {"state-0123456789abcdef"},
	}
	for k, v := range over {
		if v == "" {
			q.Del(k)
		} else {
			q.Set(k, v)
		}
	}
	return q
}

// authorize returns the status and the Location it redirected to.
func (f *fixture) authorize(q url.Values) (int, *url.URL) {
	w := httptest.NewRecorder()
	f.h.Authorize(w, httptest.NewRequest("GET", "/oauth/authorize?"+q.Encode(), nil))
	loc, _ := url.Parse(w.Header().Get("Location"))
	return w.Code, loc
}

func (f *fixture) call(path string, id *auth.Identity, body string) (int, map[string]string) {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	if id != nil {
		r = r.WithContext(auth.WithIdentity(r.Context(), *id))
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	var out map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

var ana = auth.Identity{Subject: "user_ana", Tenant: "t_ana", Email: "ana@example.com", Method: auth.MethodSession}

// signIn runs authorize then approve, and returns the code the app gets back.
func (f *fixture) signIn() string {
	f.t.Helper()
	code, loc := f.authorize(authorizeQuery(nil))
	if code != http.StatusFound || loc.Scheme+"://"+loc.Host+loc.Path != page {
		f.t.Fatalf("authorize: %d %v", code, loc)
	}
	status, out := f.call("/v1/auth/app/approve", &ana, `{"request":"`+loc.Query().Get("request")+`"}`)
	if status != http.StatusOK {
		f.t.Fatalf("approve: %d %v", status, out)
	}
	back, _ := url.Parse(out["redirect_to"])
	if back.Scheme != "dev.kiff.tafs" || back.Path != "/oauth" || back.Query().Get("state") != "state-0123456789abcdef" {
		f.t.Fatalf("redirect: %v", back)
	}
	return back.Query().Get("code")
}

// The whole way: authorize sends the sheet to the sign-in page, the signed-in
// person's approve sends it back with a code, and the code with its verifier
// is the person, once.
func TestAnAppSignInRedeemsOnceForThePerson(t *testing.T) {
	f := newFixture(t, true)
	c := f.signIn()
	who, err := f.h.Redeem(context.Background(), appsignin.ClientID, c, verifier, appsignin.RedirectURI)
	if err != nil || who.Subject != "user_ana" || who.Tenant != "t_ana" || who.Email != "ana@example.com" {
		t.Fatalf("redeem: %+v %v", who, err)
	}
	if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, c, verifier, appsignin.RedirectURI); !errors.Is(err, appsignin.ErrBadGrant) {
		t.Fatalf("a used code: %v", err)
	}
}

// A code is refused for a wrong verifier, redirect or client, after its 60
// seconds, or once a wrong try has spent it.
func TestACodeIsRefusedUnlessEverythingMatches(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		client, verifier, redirect string
		wait                       time.Duration
	}{
		{"wrong verifier", appsignin.ClientID, strings.Repeat("w", 43), appsignin.RedirectURI, 0},
		{"short verifier", appsignin.ClientID, "short", appsignin.RedirectURI, 0},
		{"verifier with a space", appsignin.ClientID, verifier + " ", appsignin.RedirectURI, 0},
		{"wrong redirect", appsignin.ClientID, verifier, "dev.kiff.tafs:/other", 0},
		{"wrong client", "someone-else", verifier, appsignin.RedirectURI, 0},
		{"after 60 seconds", appsignin.ClientID, verifier, appsignin.RedirectURI, appsignin.CodeTTL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, true)
			c := f.signIn()
			f.now = f.now.Add(tc.wait)
			if _, err := f.h.Redeem(context.Background(), tc.client, c, tc.verifier, tc.redirect); !errors.Is(err, appsignin.ErrBadGrant) {
				t.Fatalf("refused: %v", err)
			}
			// The wrong try spent it: the right one now fails too.
			f.now = f.now.Add(-tc.wait)
			if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, c, verifier, appsignin.RedirectURI); !errors.Is(err, appsignin.ErrBadGrant) {
				t.Fatalf("after a wrong try: %v", err)
			}
		})
	}
	f := newFixture(t, true)
	c := f.signIn()
	f.now = f.now.Add(appsignin.CodeTTL - time.Second)
	if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, c, verifier, appsignin.RedirectURI); err != nil {
		t.Fatalf("at 59 seconds: %v", err)
	}
	if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, "", verifier, appsignin.RedirectURI); !errors.Is(err, appsignin.ErrBadGrant) {
		t.Fatalf("no code: %v", err)
	}
}

// Authorize sends anything wrong back to the app with the error and state,
// except a redirect that isn't the app's, which is never followed.
func TestAuthorizeRefusesWhatTheContractRefuses(t *testing.T) {
	f := newFixture(t, true)
	for _, tc := range []struct {
		name string
		over map[string]string
		want string
	}{
		{"no PKCE", map[string]string{"code_challenge": "", "code_challenge_method": ""}, "invalid_request"},
		{"plain", map[string]string{"code_challenge_method": "plain"}, "invalid_request"},
		{"a challenge that isn't S256's shape", map[string]string{"code_challenge": "short"}, "invalid_request"},
		{"no state", map[string]string{"state": ""}, "invalid_request"},
		{"a short state", map[string]string{"state": "abc"}, "invalid_request"},
		{"token response", map[string]string{"response_type": "token"}, "invalid_request"},
	} {
		code, loc := f.authorize(authorizeQuery(tc.over))
		if code != http.StatusFound || loc.Scheme != "dev.kiff.tafs" || loc.Query().Get("error") != tc.want {
			t.Fatalf("%s: %d %v", tc.name, code, loc)
		}
		if s := authorizeQuery(tc.over).Get("state"); loc.Query().Get("state") != s {
			t.Fatalf("%s: state %q, want %q", tc.name, loc.Query().Get("state"), s)
		}
	}
	for _, r := range []string{"", "dev.kiff.tafs:/oauth/", "https://evil.example/oauth", "dev.kiff.tafs://oauth"} {
		if code, loc := f.authorize(authorizeQuery(map[string]string{"redirect_uri": r})); code != http.StatusBadRequest || loc.String() != "" {
			t.Fatalf("redirect %q: %d %v", r, code, loc)
		}
	}
}

// Only the eight languages and a plain email pass to the sign-in page.
func TestAuthorizePassesOnlyKnownLocalesAndAnEmailHint(t *testing.T) {
	f := newFixture(t, true)
	_, loc := f.authorize(authorizeQuery(map[string]string{"ui_locales": "de", "login_hint": "ana@example.com"}))
	if loc.Query().Get("ui_locales") != "de" || loc.Query().Get("login_hint") != "ana@example.com" || !strings.HasPrefix(loc.Query().Get("request"), "ar_") {
		t.Fatalf("passed: %v", loc.Query())
	}
	_, loc = f.authorize(authorizeQuery(map[string]string{"ui_locales": "xx", "login_hint": "Ana <ana@example.com>"}))
	if loc.Query().Has("ui_locales") || loc.Query().Has("login_hint") {
		t.Fatalf("dropped: %v", loc.Query())
	}
}

// Off: authorize answers unsupported_client, approve isn't there, and nothing redeems.
func TestOffRefusesEverything(t *testing.T) {
	f := newFixture(t, false)
	code, loc := f.authorize(authorizeQuery(nil))
	if code != http.StatusFound || loc.Query().Get("error") != "unsupported_client" {
		t.Fatalf("authorize off: %d %v", code, loc)
	}
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"ar_x"}`); status != http.StatusNotFound {
		t.Fatalf("approve off: %d", status)
	}
	if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, "c", verifier, appsignin.RedirectURI); !errors.Is(err, appsignin.ErrOff) {
		t.Fatalf("redeem off: %v", err)
	}
}

// Approve needs a signed-in person; a request works once and lapses; deny sends access_denied.
func TestApproveAndDeny(t *testing.T) {
	f := newFixture(t, true)
	request := func() string {
		_, loc := f.authorize(authorizeQuery(nil))
		return loc.Query().Get("request")
	}
	id := request()
	for _, who := range []*auth.Identity{nil, {Subject: "k", Tenant: "t", Method: auth.MethodSession, APIKey: true}, {Subject: "s", Tenant: "", Method: auth.MethodSession}} {
		if status, _ := f.call("/v1/auth/app/approve", who, `{"request":"`+id+`"}`); status != http.StatusForbidden {
			t.Fatalf("approve as %+v: %d", who, status)
		}
	}
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"`+id+`"}`); status != http.StatusOK {
		t.Fatalf("approve after refusals: %d", status)
	}
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"`+id+`"}`); status != http.StatusGone {
		t.Fatalf("a used request: %d", status)
	}
	late := request()
	f.now = f.now.Add(appsignin.RequestTTL)
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"`+late+`"}`); status != http.StatusGone {
		t.Fatalf("a lapsed request: %d", status)
	}
	status, out := f.call("/v1/auth/app/deny", &ana, `{"request":"`+request()+`"}`)
	back, _ := url.Parse(out["redirect_to"])
	if status != http.StatusOK || back.Query().Get("error") != "access_denied" || back.Query().Get("state") != "state-0123456789abcdef" || back.Query().Has("code") {
		t.Fatalf("deny: %d %v", status, back)
	}
	// The page's close after a failure: server_error, with the app's own state,
	// and no code. The request is spent.
	failed := request()
	status, out = f.call("/v1/auth/app/fail", &ana, `{"request":"`+failed+`"}`)
	back, _ = url.Parse(out["redirect_to"])
	if status != http.StatusOK || back.Query().Get("error") != "server_error" || back.Query().Get("state") != "state-0123456789abcdef" || back.Query().Has("code") {
		t.Fatalf("fail: %d %v", status, back)
	}
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"`+failed+`"}`); status != http.StatusGone {
		t.Fatalf("approve after the close: %d", status)
	}
	if status, _ := f.call("/v1/auth/app/approve", &ana, `{"request":"x","more":1}`); status != http.StatusBadRequest {
		t.Fatalf("an unknown field: %d", status)
	}
}

// Approving needs a recent sign-in, as the device flow's approve does: the
// code mints a session that approves held calls.
func TestApproveNeedsARecentSignIn(t *testing.T) {
	f := &fixture{t: t, now: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
	f.h = appsignin.New(true, page, appsignin.WithClock(func() time.Time { return f.now }),
		appsignin.WithStepUp(&auth.StepUp{Window: auth.StepUpWindow}))
	f.mux = http.NewServeMux()
	f.h.RegisterAuthenticated(f.mux)
	f.h.RegisterPerson(f.mux)
	_, loc := f.authorize(authorizeQuery(nil))
	id := loc.Query().Get("request")
	old, recent := 11*time.Minute, 2*time.Minute
	stale := ana
	stale.FactorAge = &old
	if status, _ := f.call("/v1/auth/app/approve", &stale, `{"request":"`+id+`"}`); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("an 11-minute-old sign-in: %d", status)
	}
	fresh := ana
	fresh.FactorAge = &recent
	// The refusal didn't spend the request: the fresh sign-in approves it.
	if status, out := f.call("/v1/auth/app/approve", &fresh, `{"request":"`+id+`"}`); status != http.StatusOK || !strings.Contains(out["redirect_to"], "code=") {
		t.Fatalf("a 2-minute-old sign-in: %d %v", status, out)
	}
}

// A code used again after it was spent is a Replay: invalid_grant to the app,
// naming what the first use made so the token route can end it; told once,
// and forgotten after SpentTTL.
func TestASpentCodeUsedAgainIsAReplayNamingWhatItMade(t *testing.T) {
	f := newFixture(t, true)
	c := f.signIn()
	ctx := context.Background()
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c, verifier, appsignin.RedirectURI); err != nil {
		t.Fatal(err)
	}
	f.h.Minted(c, "ses_1", "dev_1")
	_, err := f.h.Redeem(ctx, appsignin.ClientID, c, verifier, appsignin.RedirectURI)
	var r *appsignin.Replay
	if !errors.As(err, &r) || r.SessionID != "ses_1" || r.DeviceID != "dev_1" || !errors.Is(err, appsignin.ErrBadGrant) {
		t.Fatalf("replay: %v", err)
	}
	// A second replay is told again: ending a session twice is harmless.
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c, verifier, appsignin.RedirectURI); !errors.As(err, &r) || r.SessionID != "ses_1" {
		t.Fatalf("a second replay: %v", err)
	}
	// A code a wrong try spent: its replay names nothing, since nothing was made.
	c2 := f.signIn()
	_, _ = f.h.Redeem(ctx, appsignin.ClientID, c2, strings.Repeat("w", 43), appsignin.RedirectURI)
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c2, verifier, appsignin.RedirectURI); !errors.As(err, &r) || r.SessionID != "" {
		t.Fatalf("replay of a code a wrong try spent: %v", err)
	}
	// After SpentTTL it's just unknown.
	c3 := f.signIn()
	_, _ = f.h.Redeem(ctx, appsignin.ClientID, c3, verifier, appsignin.RedirectURI)
	f.now = f.now.Add(appsignin.SpentTTL)
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c3, verifier, appsignin.RedirectURI); errors.As(err, &r) || !errors.Is(err, appsignin.ErrBadGrant) {
		t.Fatalf("after SpentTTL: %v", err)
	}
}

// A replay that lands between the first use's Redeem and its Minted: the
// replay names nothing yet, and Minted then says so, so the first use ends
// what it made instead of handing it over.
func TestAReplayWhileTheFirstUseMintsEndsWhatItMakes(t *testing.T) {
	f := newFixture(t, true)
	c := f.signIn()
	ctx := context.Background()
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c, verifier, appsignin.RedirectURI); err != nil {
		t.Fatal(err)
	}
	var r *appsignin.Replay
	if _, err := f.h.Redeem(ctx, appsignin.ClientID, c, verifier, appsignin.RedirectURI); !errors.As(err, &r) || r.SessionID != "" {
		t.Fatalf("the replay before Minted: %v", err)
	}
	if !f.h.Minted(c, "ses_1", "dev_1") {
		t.Fatal("Minted didn't say the code was used again")
	}
	// Without a replay, Minted says nothing.
	c2 := f.signIn()
	_, _ = f.h.Redeem(ctx, appsignin.ClientID, c2, verifier, appsignin.RedirectURI)
	if f.h.Minted(c2, "ses_2", "") {
		t.Fatal("Minted said a code no one replayed was used again")
	}
}

// KIFF_APP_SIGNIN reads "on" and "test" only; anything else, a typo or a
// stray case, is off, never on for everyone.
func TestTheSwitchIsOffUnlessExactlyOnOrTest(t *testing.T) {
	for v, want := range map[string][2]bool{
		"on": {true, false}, " on ": {true, false}, "test": {true, true},
		"": {false, false}, "off": {false, false}, "ON": {false, false}, "true": {false, false}, "tests": {false, false}, "1": {false, false},
	} {
		if on, test := appsignin.Switch(v); on != want[0] || test != want[1] {
			t.Errorf("Switch(%q) = %v, %v; want %v, %v", v, on, test, want[0], want[1])
		}
	}
}

// "test": the routes are up, a listed tenant signs in as with "on", and any
// other is sent back to the app at approve with unsupported_client and no
// code, so the token route has nothing to redeem for it (and no consent or
// session is ever made). An empty list refuses everyone.
func TestTestModeLetsOnlyTheListedTenantsSignIn(t *testing.T) {
	newTest := func(tenants ...string) *fixture {
		f := &fixture{t: t, now: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
		f.h = appsignin.New(true, page, appsignin.WithClock(func() time.Time { return f.now }), appsignin.WithOnlyTenants(tenants))
		f.mux = http.NewServeMux()
		f.h.RegisterAuthenticated(f.mux)
		f.h.RegisterPerson(f.mux)
		return f
	}
	refused := func(f *fixture, who auth.Identity) {
		t.Helper()
		code, loc := f.authorize(authorizeQuery(nil))
		if code != http.StatusFound || loc.Scheme+"://"+loc.Host+loc.Path != page {
			t.Fatalf("authorize in test mode: %d %v", code, loc)
		}
		status, out := f.call("/v1/auth/app/approve", &who, `{"request":"`+loc.Query().Get("request")+`"}`)
		back, _ := url.Parse(out["redirect_to"])
		if status != http.StatusOK || back.Query().Get("error") != "unsupported_client" || back.Query().Has("code") ||
			back.Query().Get("state") != "state-0123456789abcdef" {
			t.Fatalf("approve for %s: %d %v", who.Tenant, status, back)
		}
		if again, _ := f.call("/v1/auth/app/approve", &who, `{"request":"`+loc.Query().Get("request")+`"}`); again != http.StatusGone {
			t.Fatalf("the refused request was kept: %d", again)
		}
	}

	// Listed: the whole way, as with "on".
	f := newTest("t_ana")
	if who, err := f.h.Redeem(context.Background(), appsignin.ClientID, f.signIn(), verifier, appsignin.RedirectURI); err != nil || who.Tenant != "t_ana" {
		t.Fatalf("a listed tenant: %+v %v", who, err)
	}
	// Not listed, even differing only in case: refused, no code to redeem.
	for _, other := range []string{"t_bob", "T_ANA"} {
		refused(f, auth.Identity{Subject: "user_" + other, Tenant: other, Email: "x@example.com", Method: auth.MethodSession})
	}
	if _, err := f.h.Redeem(context.Background(), appsignin.ClientID, "made-up", verifier, appsignin.RedirectURI); !errors.Is(err, appsignin.ErrBadGrant) {
		t.Fatalf("redeem with no code minted: %v", err)
	}
	// An empty list refuses everyone, the tenant that was listed above too.
	refused(newTest(), ana)
}

// statesOf is auth.AccountStates from a map; fail makes every read fail.
type statesOf struct {
	erasing map[string]bool
	fail    bool
}

func (s statesOf) Erasing(_ context.Context, tenantID string) (bool, error) {
	if s.fail {
		return false, errors.New("tenants down")
	}
	return s.erasing[tenantID], nil
}

// The app is never signed in to an account being deleted, even one the person
// names; the request is kept, so the page can still close it with its state.
func TestApproveRefusesAnAccountBeingDeleted(t *testing.T) {
	for _, c := range []struct {
		states statesOf
		status int
	}{{statesOf{erasing: map[string]bool{"t_ana": true}}, http.StatusConflict}, {statesOf{fail: true}, http.StatusServiceUnavailable}} {
		f := &fixture{t: t, now: time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)}
		f.h = appsignin.New(true, page, appsignin.WithClock(func() time.Time { return f.now }), appsignin.WithAccountStates(c.states))
		f.mux = http.NewServeMux()
		f.h.RegisterAuthenticated(f.mux)
		f.h.RegisterPerson(f.mux)
		_, loc := f.authorize(authorizeQuery(nil))
		id := loc.Query().Get("request")
		if status, out := f.call("/v1/auth/app/approve", &ana, `{"request":"`+id+`"}`); status != c.status || out["redirect_to"] != "" {
			t.Fatalf("approve: %d %v, want %d", status, out, c.status)
		}
		status, out := f.call("/v1/auth/app/fail", &ana, `{"request":"`+id+`"}`)
		back, _ := url.Parse(out["redirect_to"])
		if status != http.StatusOK || back.Query().Get("error") != "server_error" || back.Query().Get("state") != "state-0123456789abcdef" {
			t.Fatalf("the close after it: %d %v", status, out)
		}
	}
}
