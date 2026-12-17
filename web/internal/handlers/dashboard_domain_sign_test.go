package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// signAPI serves the draft the sign page reads and its activate: activate
// answers status and records the digest and language it was sent.
type signAPI struct {
	draft          map[string]any
	draftStatus    int
	activateStatus int
	activateBody   map[string]any
	gotDigest      string
	gotLang        string
	readLang       string
	// current, when set, is the draft's digest at activate: a digest sent
	// that isn't it gets KIFF's 409, and only a match activates.
	current   string
	activated bool
}

func (a *signAPI) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONForTest(w, http.StatusOK, map[string]any{"subject": "alice", "tenant_id": "ten-c"})
	})
	mux.HandleFunc("GET /v1/me/domain/draft", func(w http.ResponseWriter, r *http.Request) {
		a.readLang = r.Header.Get("Accept-Language")
		status := a.draftStatus
		if status == 0 {
			status = http.StatusOK
		}
		writeJSONForTest(w, status, a.draft)
	})
	mux.HandleFunc("POST /v1/me/domain/draft/activate", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Digest string `json:"digest"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.gotDigest, a.gotLang = body.Digest, r.Header.Get("Accept-Language")
		if a.current != "" && body.Digest != a.current {
			writeJSONForTest(w, http.StatusConflict, map[string]any{"error": "draft_changed"})
			return
		}
		a.activated = a.activateStatus == http.StatusOK
		writeJSONForTest(w, a.activateStatus, a.activateBody)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

var signDigest = strings.Repeat("e", 64)

func TestSignPage_ShowsTheLinesAndSignsWhatWasRead(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	api := &signAPI{draft: map[string]any{"digest": signDigest, "lines": []string{"Eine Bestellung: neu → bezahlt", "Signing replaces the rules in force."}},
		activateStatus: http.StatusOK, activateBody: map[string]any{"domain": "gamma", "version": 2}}
	gated := newDomainsMux(t, api.server(t), mgr)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/domain-draft?back=%2Fdashboard%2Fdomains%2Fgamma%2Fedit", nil)
	req.Header.Set("Accept-Language", "de-DE")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{"Eine Bestellung: neu → bezahlt", `lang="de"`, `name="digest" value="` + signDigest + `"`, ">Sign<",
		`href="/dashboard/domains/gamma/edit"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the sign page lacks %q", want)
		}
	}
	if api.readLang != "de" {
		t.Errorf("the lines were read in %q, want de", api.readLang)
	}

	form := url.Values{"digest": {signDigest}}
	req = httptest.NewRequest(http.MethodPost, "/dashboard/domain-draft?lang=de", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec = httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard/domains/gamma" {
		t.Errorf("sign = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if api.gotDigest != signDigest || api.gotLang != "de" {
		t.Errorf("signed %q in %q, want the digest read, in de", api.gotDigest, api.gotLang)
	}
}

// Invariant: Sign sends the digest of the draft the page showed, never one read again at the POST
// Category: consent
// Attack: the draft changes between the page and Sign; a handler that re-reads it and sends its fresh digest brings rules into force the owner never read
// Refused: the page's digest goes to KIFF, KIFF's 409 fires, nothing comes into force and the page says the rules changed
func TestSignPage_SignsTheDigestThePageShowedNotTheDraftsNewOne(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	api := &signAPI{draft: map[string]any{"digest": signDigest, "lines": []string{"An order goes: new → paid"}},
		activateStatus: http.StatusOK, activateBody: map[string]any{"domain": "gamma", "version": 2}}
	gated := newDomainsMux(t, api.server(t), mgr)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/domain-draft", nil)
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `name="digest" value="`+signDigest+`"`) {
		t.Fatalf("the page doesn't carry the digest it showed")
	}

	// The draft changes after the page was read.
	changed := strings.Repeat("f", 64)
	api.draft = map[string]any{"digest": changed, "lines": []string{"An order goes: new → refunded"}}
	api.current = changed

	req = httptest.NewRequest(http.MethodPost, "/dashboard/domain-draft", strings.NewReader(url.Values{"digest": {signDigest}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec = httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if api.gotDigest != signDigest {
		t.Errorf("Sign sent %q, want the digest the page showed", api.gotDigest)
	}
	if api.activated {
		t.Errorf("a draft changed since it was read came into force")
	}
	if rec.Code == http.StatusSeeOther || !strings.Contains(rec.Body.String(), "These rules changed after you read them") {
		t.Errorf("sign over a changed draft = %d, without saying the rules changed", rec.Code)
	}
}

func TestSignPage_ARefusalSignsNothingAndSaysWhy(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		status int
		body   map[string]any
		want   string
	}{
		"changed since read": {http.StatusConflict, map[string]any{"error": "draft_changed"}, "These rules changed after you read them"},
		"the plan's cap":     {http.StatusForbidden, map[string]any{"code": "domain_limit_reached"}, "domain limit. Delete a domain"},
		"the role":           {http.StatusForbidden, map[string]any{"code": "domain_manage_forbidden"}, "Your role on this account"},
		"unworded":           {http.StatusUnprocessableEntity, map[string]any{"error": "draft_unworded"}, "be signed as they are"},
		"anything else":      {http.StatusInternalServerError, map[string]any{"error": "pq: boom"}, "Nothing was signed. Try again"},
	} {
		mgr := newOnboardingTestSessionManager(t)
		api := &signAPI{draft: map[string]any{"digest": signDigest, "lines": []string{"An order goes: new → paid"}}, activateStatus: c.status, activateBody: c.body}
		gated := newDomainsMux(t, api.server(t), mgr)
		req := httptest.NewRequest(http.MethodPost, "/dashboard/domain-draft", strings.NewReader(url.Values{"digest": {signDigest}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(issueOnboardingSession(t, mgr))
		rec := httptest.NewRecorder()
		gated.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, c.want) || strings.Contains(body, "pq:") {
			t.Errorf("%s: %d, the page lacks %q", name, rec.Code, c.want)
		}
	}
}

func TestSignPage_ADraftWithoutLinesCantBeSigned(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		draft  map[string]any
		status int
		want   string
	}{
		"unworded": {map[string]any{"digest": signDigest, "lines_error": "unworded"}, http.StatusOK, "put these rules in words in your language"},
		"invalid": {map[string]any{"digest": signDigest, "lines_error": "invalid",
			"issues": []map[string]any{{"path": "actions[0].executor", "message": "unknown executor"}}}, http.StatusOK, "unknown executor"},
		"no draft":         {map[string]any{"error": "not found"}, http.StatusNotFound, "no rules waiting for your signature"},
		"the draft unread": {map[string]any{"error": "boom"}, http.StatusInternalServerError, "they can&#39;t be signed"},
		"in force unread":  {map[string]any{"digest": signDigest, "lines_error": "unknown"}, http.StatusOK, "which rules are in force now"},
	} {
		mgr := newOnboardingTestSessionManager(t)
		api := &signAPI{draft: c.draft, draftStatus: c.status}
		body := getDomains(t, newDomainsMux(t, api.server(t), mgr), mgr, "/dashboard/domain-draft?back=%2F%2Fevil.example%2Fx")
		if !strings.Contains(body, c.want) {
			t.Errorf("%s: the page lacks %q", name, c.want)
		}
		if strings.Contains(body, ">Sign<") || strings.Contains(body, `name="digest"`) {
			t.Errorf("%s: a draft without lines can be signed", name)
		}
		if name == "the draft unread" && strings.Contains(body, "which rules are in force now") {
			t.Errorf("an unread draft is said as the rules in force unread")
		}
		if strings.Contains(body, "evil.example") {
			t.Errorf("%s: an off-site back link was followed", name)
		}
	}
}
