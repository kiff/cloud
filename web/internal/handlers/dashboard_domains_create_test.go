package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// createDomainAPI serves GET /v1/me (for page chrome), GET /v1/me/domains
// (one domain, "beta"), GET /v1/me/domain/draft and PUT
// /v1/me/domain/draft with a configurable status and body: the dashboard's
// create saves a draft the person then reads and signs. It never creates a
// domain directly.
func createDomainAPI(t *testing.T, status int, body map[string]any) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			http.Error(w, "missing bearer", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	mux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONForTest(w, http.StatusOK, map[string]any{
			"subject": "alice", "email": "alice@example.com",
			"tenant_id": "ten-c", "tenant_slug": "alice-team",
			"tenant_display_name": "Alice's Team", "api_key": true,
		})
	})
	mux.HandleFunc("GET /v1/me/domains", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONForTest(w, http.StatusOK, map[string]any{"domains": []any{map[string]any{"name": "beta"}}})
	})
	mux.HandleFunc("GET /v1/me/domain/draft", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONForTest(w, http.StatusOK, map[string]any{"yaml": "domain: gamma\nentity: Order\n"})
	})
	mux.HandleFunc("PUT /v1/me/domain/draft", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONForTest(w, status, body)
	})
	mux.HandleFunc("POST /v1/me/domains", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the dashboard created a domain with no signature")
		w.WriteHeader(http.StatusInternalServerError)
	})
	return srv
}

// saved is a draft the API saved, worded, for the domain named.
func saved(name string) map[string]any {
	return map[string]any{"yaml": "domain: " + name, "digest": strings.Repeat("d", 64),
		"parsed": map[string]any{"domain": name}, "lines": []string{"An order goes: new → paid"}}
}

func TestNewDomain_RendersForm(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusCreated, map[string]any{"domain": "gamma"})
	gated := newDomainsMux(t, srv, mgr)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/domains/new", nil)
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard/domains/new: status %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"New domain", `action="/dashboard/domains"`, `name="yaml"`, "Create domain"} {
		if !strings.Contains(body, want) {
			t.Errorf("new-domain form missing %q", want)
		}
	}
}

func TestCreateDomain_SuccessRedirects(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusOK, saved("gamma"))
	gated := newDomainsMux(t, srv, mgr)

	form := url.Values{"yaml": {"domain: gamma\nentity: Order\n"}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	// The person reads the rules and signs them: nothing is in force yet.
	if loc := rec.Header().Get("Location"); loc != "/dashboard/domain-draft?back=%2Fdashboard%2Fdomains%2Fnew%3Fdraft%3D1" {
		t.Errorf("redirect = %q, want the sign page", loc)
	}
}

func TestCreateDomain_ConflictRerendersWithYAML(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusOK, saved("beta"))
	gated := newDomainsMux(t, srv, mgr)

	const yaml = "domain: beta\nentity: Order\n"
	form := url.Values{"yaml": {yaml}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("conflict create status = %d, want 200 (re-render); body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "already exists") {
		t.Errorf("conflict page missing the name-taken message; body=%s", body)
	}
	// The posted YAML is preserved so the user does not lose their work.
	if !strings.Contains(body, "domain: beta") {
		t.Errorf("conflict page did not preserve the posted YAML")
	}
}

func TestCreateDomain_ValidationRerendersWithIssues(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusOK, map[string]any{
		"yaml": "domain: gamma", "lines_error": "invalid",
		"issues": []map[string]any{
			{"path": "actions[0].executor", "message": "unknown executor"},
		},
	})
	gated := newDomainsMux(t, srv, mgr)

	form := url.Values{"yaml": {"domain: gamma\nentity: Order\n"}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("invalid create status = %d, want 200 (re-render); body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"actions[0].executor", "unknown executor"} {
		if !strings.Contains(body, want) {
			t.Errorf("validation page missing issue text %q", want)
		}
	}
}

func TestCreateDomain_LimitReachedRerenders(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusForbidden, map[string]any{
		"error":       "domain limit reached for this plan; delete a domain or upgrade",
		"code":        "domain_limit_reached",
		"max_domains": 5, "count": 5,
	})
	gated := newDomainsMux(t, srv, mgr)

	form := url.Values{"yaml": {"domain: gamma\nentity: Order\n"}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("limit-reached create status = %d, want 200 (re-render); body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "domain limit") {
		t.Errorf("limit-reached page missing the upgrade/delete message; body=%s", rec.Body.String())
	}
}

func TestCreateDomain_EmptyYAMLRerenders(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusCreated, map[string]any{"domain": "gamma"})
	gated := newDomainsMux(t, srv, mgr)

	form := url.Values{"yaml": {"   "}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("empty create status = %d, want 200 (re-render); body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Paste the domain YAML") {
		t.Errorf("empty create did not prompt for YAML")
	}
}

// A failure KIFF has no words for reads as one plain line: the error itself
// goes to the log, never in front of a person.
func TestCreateDomain_AnUnwordedFailureNeverShowsTheError(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	srv := createDomainAPI(t, http.StatusInternalServerError, map[string]any{"error": "pq: deadlock detected on relation domains"})
	gated := newDomainsMux(t, srv, mgr)

	form := url.Values{"yaml": {"domain: gamma\nentity: Order\n"}}
	req := httptest.NewRequest(http.MethodPost, "/dashboard/domains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(issueOnboardingSession(t, mgr))
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Could not create the domain. Try again in a moment.") {
		t.Fatalf("status %d; the page doesn't say the plain line; body=%s", rec.Code, body)
	}
	for _, raw := range []string{"deadlock", "pq:", "status 500"} {
		if strings.Contains(body, raw) {
			t.Errorf("the page shows %q", raw)
		}
	}
}

// Back from the sign page, the form holds the draft's YAML to change.
func TestNewDomain_BackFromSigningHoldsTheDraft(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	gated := newDomainsMux(t, createDomainAPI(t, http.StatusOK, saved("gamma")), mgr)
	if body := getDomains(t, gated, mgr, "/dashboard/domains/new?draft=1"); !strings.Contains(body, "domain: gamma") {
		t.Errorf("the form doesn't hold the draft")
	}
	if body := getDomains(t, gated, mgr, "/dashboard/domains/new"); strings.Contains(body, "domain: gamma") {
		t.Errorf("a new form holds the draft")
	}
}
