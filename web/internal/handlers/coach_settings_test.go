package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/tafscloud"
	"github.com/kiff/cloud/web/internal/words"
)

type fakeCoachAPI struct {
	view            tafscloud.CoachSettingsView
	readErr, setErr error
	bearer          string
	got             *tafscloud.CoachSettings
}

func (f *fakeCoachAPI) CoachSettings(_ context.Context, bearer string) (tafscloud.CoachSettingsView, error) {
	f.bearer = bearer
	return f.view, f.readErr
}

func (f *fakeCoachAPI) SetCoachSettings(_ context.Context, bearer string, s tafscloud.CoachSettings) (tafscloud.CoachSettingsView, error) {
	f.bearer = bearer
	f.got = &s
	return f.view, f.setErr
}

// A member's view: Admin isn't theirs, the device hand has no tools yet,
// and tafs cloud sends a mode, a hand and a stamp the page has no words for.
func memberView() tafscloud.CoachSettingsView {
	return tafscloud.CoachSettingsView{
		Settings: tafscloud.CoachSettings{Mode: "go", Hands: []string{"app", "web", "connections"}, Minutes: 60},
		Modes: []tafscloud.CoachMode{
			{ID: "ask", MaxMinutes: 60, Allowed: true},
			{ID: "go", MaxMinutes: 1440, Allowed: true},
			{ID: "admin", MaxMinutes: 240, Allowed: false},
			{ID: "later_mode", MaxMinutes: 5, Allowed: true},
		},
		Hands:  []tafscloud.CoachHand{{ID: "app", Tools: true}, {ID: "web", Tools: true}, {ID: "device"}, {ID: "connections", Tools: true}, {ID: "later_hand", Tools: true}},
		Stamps: []string{"money_and_cards", "first_send", "deletes", "sign_ins_and_keys", "store", "legal_and_owner", "install", "later_stamp"},
	}
}

func coachRequest(method, target string, form url.Values, signedIn bool) *http.Request {
	var r *http.Request
	if form != nil {
		r = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	if signedIn {
		r = r.WithContext(withSession(r.Context(), session.Session{Subject: "alice", Bearer: "bearer-1", ExpiresAt: time.Now().Add(time.Hour)}))
	}
	return r
}

func serveCoach(api *fakeCoachAPI, r *http.Request) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	NewCoachSettingsHandler(api, StaticBearerSource(), nil).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func TestCoachSettingsPageSpeaksTheAppsLanguage(t *testing.T) {
	t.Parallel()
	api := &fakeCoachAPI{view: memberView()}
	rec := serveCoach(api, coachRequest(http.MethodGet, CoachSettingsPath+"?lang=de", nil, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if api.bearer != "bearer-1" {
		t.Errorf("tafs cloud got bearer %q, want the session's", api.bearer)
	}
	body := rec.Body.String()
	de := words.CoachIn("de")
	if !strings.Contains(body, `<html lang="de">`) {
		t.Error("page isn't marked German")
	}
	for _, want := range []string{de.Intro, de.ModeGo, de.ModeAdminBody, de.MinutesTitle, de.Stamps[0], de.Stamps[6], de.StepLogBody, de.Save} {
		if !strings.Contains(body, htmlText(want)) {
			t.Errorf("page lacks %q", want)
		}
	}
	// Ids are never shown raw: unknown ones are left out.
	for _, raw := range []string{"later_mode", "later_hand", "later_stamp", "money_and_cards"} {
		if strings.Contains(body, raw) {
			t.Errorf("page shows the raw id %q", raw)
		}
	}
	if !strings.Contains(body, `value="admin" disabled`) {
		t.Error("a member's Admin isn't disabled")
	}
	if !strings.Contains(body, `value="device" disabled`) {
		t.Error("a hand with no tools isn't disabled")
	}
	if !strings.Contains(body, `value="go" checked`) {
		t.Error("the kept mode isn't selected")
	}
	if !strings.Contains(body, `max="1440"`) {
		t.Error("minutes aren't capped at the longest mode the person may set")
	}
}

func TestCoachSettingsPageLanguageFallbacks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ target, header, want string }{
		{"?lang=ar", "", `<html lang="ar" dir="rtl">`},
		{"?lang=pt-br", "", `<html lang="pt-BR">`},
		{"", "fr-CA,fr;q=0.9", `<html lang="fr">`},
		{"?lang=xx", "", `<html lang="en">`},
	} {
		r := coachRequest(http.MethodGet, CoachSettingsPath+c.target, nil, true)
		if c.header != "" {
			r.Header.Set("Accept-Language", c.header)
		}
		rec := serveCoach(&fakeCoachAPI{view: memberView()}, r)
		if !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%q %q: page lacks %s", c.target, c.header, c.want)
		}
	}
}

func TestCoachSettingsSignedOutGoesToSignIn(t *testing.T) {
	t.Parallel()
	rec := serveCoach(&fakeCoachAPI{}, coachRequest(http.MethodGet, CoachSettingsPath+"?lang=it", nil, false))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/sign-in?next=") {
		t.Fatalf("no session: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = serveCoach(&fakeCoachAPI{readErr: tafscloud.ErrSignedOut}, coachRequest(http.MethodGet, CoachSettingsPath, nil, true))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/sign-in?next=") {
		t.Fatalf("tafs cloud signed out: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestCoachSettingsReadFailureShowsNoForm(t *testing.T) {
	t.Parallel()
	rec := serveCoach(&fakeCoachAPI{readErr: errors.New("tafscloud: GET /v1/coach/settings: 502")}, coachRequest(http.MethodGet, CoachSettingsPath+"?lang=es", nil, true))
	body := rec.Body.String()
	if !strings.Contains(body, htmlText(words.CoachIn("es").Unavailable)) {
		t.Error("no can't-read line")
	}
	if strings.Contains(body, "<form") {
		t.Error("a form with nothing kept behind it")
	}
}

func TestCoachSettingsSaveSendsTheForm(t *testing.T) {
	t.Parallel()
	api := &fakeCoachAPI{view: memberView()}
	form := url.Values{"mode": {"ask"}, "hands": {"app", "web"}, "minutes": {"30"}, "lang": {"fr"}}
	r := coachRequest(http.MethodPost, CoachSettingsPath, form, true)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := serveCoach(api, r)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != CoachSettingsPath+"?saved=1&lang=fr" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
	}
	want := tafscloud.CoachSettings{Mode: "ask", Hands: []string{"app", "web"}, Minutes: 30}
	if api.got == nil || !reflect.DeepEqual(*api.got, want) {
		t.Fatalf("sent %+v, want %+v", api.got, want)
	}

	// No hand ticked is sent as an empty list, for tafs cloud to refuse.
	api = &fakeCoachAPI{view: memberView()}
	r = coachRequest(http.MethodPost, CoachSettingsPath, url.Values{"mode": {"go"}, "minutes": {"60"}}, true)
	serveCoach(api, r)
	if api.got == nil || api.got.Hands == nil || len(api.got.Hands) != 0 {
		t.Fatalf("no hands sent as %#v", api.got)
	}

	rec = serveCoach(&fakeCoachAPI{view: memberView()}, coachRequest(http.MethodGet, CoachSettingsPath+"?saved=1&lang=fr", nil, true))
	if !strings.Contains(rec.Body.String(), htmlText(words.CoachIn("fr").Saved)) {
		t.Error("no saved line")
	}
}

func TestCoachSettingsRefusedShowsWhatsKept(t *testing.T) {
	t.Parallel()
	api := &fakeCoachAPI{view: memberView(), setErr: tafscloud.ErrRefused}
	form := url.Values{"mode": {"admin"}, "hands": {"app"}, "minutes": {"60"}, "lang": {"nl"}}
	rec := serveCoach(api, coachRequest(http.MethodPost, CoachSettingsPath, form, true))
	body := rec.Body.String()
	if !strings.Contains(body, htmlText(words.CoachIn("nl").Refused)) {
		t.Error("no refused line, in the form's language")
	}
	if !strings.Contains(body, `value="go" checked`) || strings.Contains(body, `value="admin" checked`) {
		t.Error("the page shows what was refused, not what's kept")
	}
}

func TestCoachSettingsRefusesAnotherSitesForm(t *testing.T) {
	t.Parallel()
	api := &fakeCoachAPI{view: memberView()}
	r := coachRequest(http.MethodPost, CoachSettingsPath, url.Values{"mode": {"admin"}, "hands": {"app"}, "minutes": {"240"}}, true)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := serveCoach(api, r)
	if rec.Code != http.StatusForbidden || api.got != nil {
		t.Fatalf("%d, sent %+v", rec.Code, api.got)
	}
}

// htmlText is s as html/template writes it in text.
func htmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "'", "&#39;", "<", "&lt;", ">", "&gt;", `"`, "&#34;").Replace(s)
}
