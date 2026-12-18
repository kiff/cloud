package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// tafs on the web signs in through this page too (apps/api's appsignin.WebRedirectURI, "https://tafs.kiff.dev/"): the
// API sends the sheet back to that page, and the page lets it go there, exactly there, as it does the app's redirect.
// One row per way into the answer; a sheet sent anywhere else on or beside that host is the failed page, never a
// redirect. The owner's first web sign-in (an iPad's Chrome) met the failed page here, since only the app's was taken.
func TestAppSignIn_TafsOnTheWebGetsItsSheetBackAndNothingElseDoes(t *testing.T) {
	t.Parallel()
	const ipad = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1"
	const windows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	back := func(t *testing.T, to, ua string) *httptest.ResponseRecorder {
		_, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"`+to+`"}`)
		mux, sessions := appSignIn(t, client, script{}, noon)
		r := signedInForRequest(t, sessions, httptest.NewRequest(http.MethodGet, "/sign-in/app?request="+appReq, nil), appReq)
		r.Header.Set("User-Agent", ua)
		r.AddCookie(formMark(sessions, appReq, noon.Add(-2*time.Minute)))
		return serve(mux, r)
	}
	post := func(t *testing.T, to, answer string) *httptest.ResponseRecorder {
		_, client := newAppAPI(t, http.StatusOK, `{"redirect_to":"`+to+`"}`)
		mux, sessions := appSignIn(t, client, script{}, noon)
		return appPost(t, mux, sessions, "request="+appReq+"&answer="+answer)
	}
	rows := []struct {
		name string
		run  func(t *testing.T) *httptest.ResponseRecorder
		to   string
	}{
		{"back from the form, an iPad's browser", func(t *testing.T) *httptest.ResponseRecorder {
			return back(t, "https://tafs.kiff.dev/?code=c1&state=s1", ipad)
		}, "https://tafs.kiff.dev/?code=c1&state=s1"},
		// A computer's browser is told it's signed in only for the app, which it hands off to: the web is the page itself.
		{"back from the form, a computer's browser", func(t *testing.T) *httptest.ResponseRecorder {
			return back(t, "https://tafs.kiff.dev/?code=c2&state=s2", windows)
		}, "https://tafs.kiff.dev/?code=c2&state=s2"},
		{"continue", func(t *testing.T) *httptest.ResponseRecorder {
			return post(t, "https://tafs.kiff.dev/?code=c3&state=s3", "continue")
		}, "https://tafs.kiff.dev/?code=c3&state=s3"},
		{"cancel", func(t *testing.T) *httptest.ResponseRecorder {
			return post(t, "https://tafs.kiff.dev/?error=access_denied&state=s4", "cancel")
		}, "https://tafs.kiff.dev/?error=access_denied&state=s4"},
	}
	for _, row := range rows {
		rec := row.run(t)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != row.to {
			t.Errorf("%s: %d → %q, want 303 → %q", row.name, rec.Code, rec.Header().Get("Location"), row.to)
		}
	}
	for _, to := range []string{
		"https://tafs.kiff.dev.evil.example/?code=c",
		"https://tafs.kiff.dev/x?code=c",
		"https://tafs.kiff.dev?code=c",
		"https://tafs.kiff.dev/",
		"https://tafs.kiff.dev:8443/?code=c",
		"http://tafs.kiff.dev/?code=c",
		"https://evil.example/?u=https://tafs.kiff.dev/?code=c",
	} {
		for _, rec := range []*httptest.ResponseRecorder{post(t, to, "continue"), back(t, to, ipad), back(t, to, windows)} {
			if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" {
				t.Errorf("%s: %d → %q, want the failed page", to, rec.Code, rec.Header().Get("Location"))
			}
		}
	}
}

// A web request the page can't go on with, closed by the API, sends "Back to the app" to the web's own page with its
// state, as the app's does; anywhere else the API might answer is the plain way back.
func TestAppSignIn_AFailedWebRequestGoesBackToTheWeb(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ failTo, back string }{
		{"https://tafs.kiff.dev/?error=server_error&state=w1", `href="https://tafs.kiff.dev/?error=server_error&amp;state=w1"`},
		{"https://tafs.kiff.dev/x?error=server_error&state=w1", `href="dev.kiff.tafs:/oauth?error=access_denied"`},
		{"https://evil.example/?error=server_error", `href="dev.kiff.tafs:/oauth?error=access_denied"`},
	} {
		api, client := newAppAPI(t, http.StatusForbidden, `{"error":"membership_suspended"}`)
		api.failTo = c.failTo
		mux, sessions := appSignIn(t, client, script{}, noon)
		rec := appPostHeld(t, mux, sessions, "request="+appReq+"&answer=continue")
		if api.fails.Load() != 1 || !strings.Contains(rec.Body.String(), c.back) {
			t.Errorf("closed to %s: %d closes, Back to the app isn't %s", c.failTo, api.fails.Load(), c.back)
		}
	}
}
