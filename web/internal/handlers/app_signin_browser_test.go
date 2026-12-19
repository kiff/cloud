//go:build unix

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/auth"
)

// The tafs app's sign-in in a real browser, from a computer whose browser is still signed in to the provider but has
// no KIFF session: the app starts /oauth/authorize, the browser lands on /sign-in/app, the page signs the leftover
// provider session out, the person signs in on its form, the callback mints KIFF's session for the request, and the
// page answers the request, so the app gets its code. Never the site's home on the way: there the request is lost
// (a first sign-in from a computer, 30 Nov).
//
// The provider is a stand-in served by the same test server, as the real one behaves where it matters: a browser
// starts signed in; signOut with no callback leaves for the after-sign-out page, the site's home, and with a callback
// stays; the form signs the person in and goes to its forceRedirectUrl; the callback page reads the session's token.
// The pages, the callback and the request's checks are the web's own. It runs where a Chrome is found
// (findChrome: KIFF_TEST_CHROME, else a Chrome installed); on CI a missing Chrome fails it, and elsewhere it's skipped.
func TestAppSignInInABrowserWithALeftoverProviderSessionComesBackToTheApp(t *testing.T) {
	appSignInInABrowser(t, standInProviderScript, theApp)
}

// The owner's repro, 16 Dec: the app's sign-in showed the provider's sign-up step, the person took its "Sign in" link,
// signed in with their password, and the tab landed on the site's home, the app's request lost. The provider's sign-up
// step links to the provider's own sign-in page unless the page told the provider its sign-in is here (a sign-in URL of
// this site, with no sign-up URL: one page for both), and that page ends on the provider's after-sign-in URL, the
// site's home. Both ways between the two steps stay on this page and come back to the app.
func TestAppSignInInABrowserFromTheSignUpStepComesBackToTheApp(t *testing.T) {
	appSignInInABrowser(t, standInProviderScript+standInFromSignUp, theApp)
}

// tafs on the web's sign-in, end to end in a real browser (the owner's failure, 18 Dec, fixed in #849): the web client
// starts KIFF's authorize as tafs's web/src/signin.js does (its client, PKCE S256, a fresh state, tafs.kiff.dev as the
// way back), the browser lands on /sign-in/app, the person signs in on its form, the page answers the request, and the
// browser arrives on the web client's own address with the code and the state it sent: never KIFF's home, and never
// "We couldn't sign you in just now". tafs.kiff.dev is this test's server, mapped in the browser's resolver; the page
// there is a stand-in that only records the address it was opened at.
func TestTafsOnTheWebSignsInThroughThePageAndComesBackToTheWeb(t *testing.T) {
	appSignInInABrowser(t, standInProviderScript, theWeb(computerAgent))
}

// The same from an iPad's Chrome, the browser the owner signed in from: the page answers a web request the same way
// on every device, a 303 to the web, never the computer's "you're signed in" page.
func TestTafsOnTheWebSignsInFromAnIPadsChromeAndComesBackToTheWeb(t *testing.T) {
	appSignInInABrowser(t, standInProviderScript, theWeb(iPadChromeAgent))
}

// And from the provider's sign-up step, as the app's: both ways between the two steps come back to the web.
func TestTafsOnTheWebSignsInFromTheSignUpStepAndComesBackToTheWeb(t *testing.T) {
	appSignInInABrowser(t, standInProviderScript+standInFromSignUp, theWeb(computerAgent))
}

const (
	computerAgent   = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	iPadChromeAgent = "Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1"
	// webHost is tafs on the web, mapped to the test's server in the browser.
	webHost = "tafs.kiff.dev"
	// webState is the web client's state, 128 bits as base64url, as signin.js's newTrip makes it.
	webState = "Hq3kR9vXbN2mT7wLpY4cZA"
)

// signInClient is who starts the sign-in: the app (its custom scheme, the computer's "you're signed in" page after) or
// tafs on the web (its page, with the code and state in its address).
type signInClient struct {
	start     url.Values // the authorize request's query
	answer    string     // the API's approve: where the sheet goes
	userAgent string
	web       bool
}

var theApp = signInClient{
	start:  url.Values{"client_id": {"tafs-app"}, "redirect_uri": {"dev.kiff.tafs:/oauth"}, "response_type": {"code"}, "state": {"s1"}},
	answer: "dev.kiff.tafs:/oauth?code=c1&state=s1", userAgent: computerAgent,
}

func theWeb(agent string) signInClient {
	return signInClient{
		start: url.Values{"response_type": {"code"}, "client_id": {"tafs-app"}, "redirect_uri": {"https://" + webHost + "/"},
			"code_challenge": {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}, "code_challenge_method": {"S256"},
			"state": {webState}, "ui_locales": {"en"}},
		answer:    "https://" + webHost + "/?code=c1&state=" + webState,
		userAgent: agent, web: true,
	}
}

// standInFromSignUp makes the stand-in's form start on its sign-up step, as the provider's does: its "Sign in" link
// stays on the page only when the page loaded the provider with a sign-in URL of this site and no sign-up URL; else it
// goes to the provider's own sign-in page, which, signed in, leaves for the after-sign-in URL, the site's home.
const standInFromSignUp = `(function () {
  var load = window.Clerk.load;
  window.Clerk.load = async function (opts) { window.Clerk.opts = opts || {}; return load(opts); };
  var mount = window.Clerk.mountSignIn;
  window.Clerk.mountSignIn = function (box, opts) {
    var o = window.Clerk.opts || {};
    var here = typeof o.signInUrl === "string" && o.signInUrl.charAt(0) === "/" && o.signInUrl.charAt(1) !== "/" && !o.signUpUrl;
    if (!here) {
      setTimeout(function () { localStorage.setItem("stand-in-provider", "signed"); window.location.href = "/"; }, 100);
      return;
    }
    return mount(box, opts);
  };
})();`

func appSignInInABrowser(t *testing.T, script string, who signInClient) {
	t.Helper()
	chrome := findChrome()
	if chrome == "" {
		// On CI (its runners have a Chrome) it must run, never pass by skipping.
		if os.Getenv("CI") != "" {
			t.Fatal("no Chrome on CI: the app sign-in's browser test must run there")
		}
		t.Skip("no Chrome: set KIFF_TEST_CHROME to run the app sign-in in a browser")
	}

	var (
		mu    sync.Mutex
		paths []string
	)
	seen := func(p string) {
		mu.Lock()
		paths = append(paths, p)
		mu.Unlock()
	}
	var approves atomic.Int32
	var approvedFor, approvedBearer atomic.Value

	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// tafs on the web's own page, at the address the sheet came back to.
		if r.Host == webHost {
			seen("WEB " + r.Method + " " + r.URL.RequestURI())
			_, _ = w.Write([]byte("<!doctype html><title>tafs</title><p>tafs on the web.</p>"))
			return
		}
		seen(r.Method + " " + r.URL.Path)
		mux.ServeHTTP(w, r)
	}))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "https://")

	// The API: its authorize keeps the request and sends the browser to the page; its approve answers the app's
	// redirect for the signed-in person.
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/authorize":
			http.Redirect(w, r, srv.URL+"/sign-in/app?request="+appReq+"&ui_locales=en", http.StatusFound)
		case "/v1/auth/app/approve":
			var in struct{ Request string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			approvedFor.Store(in.Request)
			approvedBearer.Store(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			approves.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]string{"redirect_to": who.answer})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.Close)
	client, err := apiclient.NewSessionAwareWithTransport(api.URL, 0, api.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}

	provider := browserProvider{host: host}
	sessions := testSessions(t)
	NewAppSignInHandler(true, client, sessions, nil, provider, nil).Register(mux)
	NewAuthHandler(provider, sessions, nil).Register(mux)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><title>home</title><p>The site's home.</p>"))
	})
	// The provider's scripts, at the pinned paths the pages load them from.
	mux.HandleFunc("GET /npm/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch {
		case strings.HasPrefix(r.URL.Path, "/npm/@clerk/clerk-js@") && strings.HasSuffix(r.URL.Path, "/dist/clerk.browser.js"):
			_, _ = w.Write([]byte(script))
		case strings.HasPrefix(r.URL.Path, "/npm/@clerk/ui@") && strings.HasSuffix(r.URL.Path, "/dist/ui.browser.js"):
			_, _ = w.Write([]byte(`window.__internal_ClerkUICtor = function () {};`))
		default:
			http.NotFound(w, r)
		}
	})

	// The app's start: its authorize, in a fresh browser profile.
	start := api.URL + "/oauth/authorize?" + who.start.Encode()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// Chrome's helpers can still write to the profile as it stops: it's removed best effort, never a failure.
	profile, err := os.MkdirTemp("", "app-signin-browser-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
	cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run",
		"--ignore-certificate-errors", "--user-data-dir="+profile, "--host-resolver-rules=MAP "+webHost+":443 "+host, "--no-proxy-server",
		"--user-agent="+who.userAgent, start)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() })

	for ctx.Err() == nil {
		mu.Lock()
		home, back := false, false
		for _, p := range paths {
			home = home || p == "GET /"
			back = back || strings.HasPrefix(p, "WEB ")
		}
		mu.Unlock()
		if home || (approves.Load() > 0 && (!who.web || back)) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	got := append([]string(nil), paths...)
	mu.Unlock()
	t.Logf("the browser's requests: %q", got)

	for _, p := range got {
		if p == "GET /" {
			t.Fatalf("the browser left for the site's home, where the app's request is lost: %q", got)
		}
	}
	if approves.Load() != 1 || approvedFor.Load() != appReq || approvedBearer.Load() != "tok_ana" {
		t.Fatalf("the request wasn't answered for the person who signed in: %d approves, request %v, bearer %v; requests %q",
			approves.Load(), approvedFor.Load(), approvedBearer.Load(), got)
	}
	// The way back: the page, the form's sign-in through the callback, then the page again, which answered.
	want := []string{"GET /sign-in/app", "GET /sign-in/callback", "POST /sign-in/callback", "GET /sign-in/app"}
	if who.web {
		// Then the web's own page, once, at its address with the code and the state it sent, and nothing after.
		want = append(want, "WEB GET /?code=c1&state="+webState)
		// The browser's own favicon fetch isn't a stop.
		var web, stops []string
		for _, p := range got {
			if strings.HasSuffix(p, " /favicon.ico") {
				continue
			}
			stops = append(stops, p)
			if strings.HasPrefix(p, "WEB ") {
				web = append(web, p)
			}
		}
		if len(web) != 1 || stops[len(stops)-1] != want[len(want)-1] {
			t.Fatalf("the browser didn't come back to the web once, with its code and state, as its last stop: %q", got)
		}
	}
	i := 0
	for _, p := range got {
		if i < len(want) && p == want[i] {
			i++
		}
	}
	if i != len(want) {
		t.Fatalf("the requests don't go %q: %q", want, got)
	}
}

// standInProviderScript is the provider's browser script as the page and the callback use it. A fresh browser here
// starts signed in to the provider: the leftover session.
const standInProviderScript = `(function () {
  var key = "stand-in-provider";
  function state() { return localStorage.getItem(key) || "leftover"; }
  function set(s) { localStorage.setItem(key, s); }
  function current() {
    var s = state();
    if (s !== "leftover" && s !== "signed") return null;
    return { getToken: async function () { return s === "signed" ? "provider-token-ana" : "provider-token-leftover"; } };
  }
  window.Clerk = {
    session: null,
    load: async function () { window.Clerk.session = current(); },
    // As the provider's: with no callback it leaves for its after-sign-out page, the site's home.
    signOut: async function (callback) {
      set("none");
      window.Clerk.session = null;
      if (typeof callback === "function") { await callback(); return; }
      window.location.href = "/";
      await new Promise(function () {});
    },
    // The person signs in on the form, then the form goes where it was told.
    mountSignIn: function (box, opts) {
      var b = document.createElement("button");
      b.textContent = "Continue";
      box.appendChild(b);
      setTimeout(function () { set("signed"); window.location.href = opts.forceRedirectUrl; }, 100);
    }
  };
})();`

// browserProvider is the provider the stand-in script signs in with: its token is Ana's.
type browserProvider struct{ host string }

func (p browserProvider) Name() string                                      { return "stand-in" }
func (p browserProvider) SignInForm(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) }
func (p browserProvider) FrontendAPI() string                               { return p.host }
func (p browserProvider) PublishableKey() string                            { return "pk_test_x" }
func (p browserProvider) VerifySignIn(_ context.Context, r *http.Request) (auth.Identity, error) {
	var in struct{ Token string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Token != "provider-token-ana" {
		return auth.Identity{}, errors.New("not the person's sign-in")
	}
	return auth.Identity{Subject: "u_ana", Email: "ana@example.com", Bearer: "tok_ana"}, nil
}
