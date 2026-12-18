package handlers_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

type quickAPI struct {
	mu         sync.Mutex
	domains    []string
	createCode int
	// draft is the account's draft's domain, "" for none.
	draft   string
	drafted []string
	issued  []map[string]any
	// created counts a domain put in force without a signature: never.
	created []string
}

func (a *quickAPI) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/me/domains":
		out := []map[string]any{}
		for _, d := range a.domains {
			out = append(out, map[string]any{"name": d})
		}
		writeJSONForTest(w, http.StatusOK, map[string]any{"domains": out})
	case r.Method == http.MethodPost && (r.URL.Path == "/v1/me/domains" || r.URL.Path == "/v1/me/domain/draft/activate"):
		a.created = append(a.created, r.URL.RawQuery)
		writeJSONForTest(w, http.StatusCreated, map[string]any{})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/me/domain/draft":
		if a.draft == "" {
			writeJSONForTest(w, http.StatusNotFound, map[string]any{"error": "no draft"})
			return
		}
		writeJSONForTest(w, http.StatusOK, map[string]any{"parsed": map[string]any{"domain": a.draft}})
	case r.Method == http.MethodPut && r.URL.Path == "/v1/me/domain/draft":
		slug := r.URL.Query().Get("template")
		code := a.createCode
		if code == 0 {
			code = http.StatusOK
		}
		if code != http.StatusOK {
			out := map[string]any{"error": "account_unit_unknown"}
			if code == http.StatusForbidden {
				out = map[string]any{"error": "domain limit reached for this plan", "code": "domain_limit_reached"}
			}
			writeJSONForTest(w, code, out)
			return
		}
		a.drafted, a.draft = append(a.drafted, slug), slug
		writeJSONForTest(w, http.StatusOK, map[string]any{"parsed": map[string]any{"domain": slug}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/me/mandates":
		writeJSONForTest(w, http.StatusOK, map[string]any{"mandates": []any{}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/me/mandates":
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		a.issued = append(a.issued, body)
		writeJSONForTest(w, http.StatusOK, map[string]any{"id": body["id"], "subject": body["subject"]})
	default:
		writeJSONForTest(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func quickRig(t *testing.T, api *quickAPI) (http.Handler, *http.Cookie) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(srv.Close)
	client, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	dash := handlers.NewDashboardHandler(client, mgr, handlers.StaticBearerSource(), nil)
	mux := http.NewServeMux()
	dash.Register(mux)
	issue := httptest.NewRecorder()
	if err := mgr.Issue(issue, session.Session{Subject: "alice", Bearer: "b", Email: "a@example.com", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return handlers.RequireSession(mgr)(mux), issue.Result().Cookies()[0]
}

func postQuick(h http.Handler, c *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/cards/quick", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Invariant: a quick card's job domain comes into force only when the person signs it
// Category: consent
// Attack: issuing a quick card for a job with no domain puts KIFF's template in force with rules the person never read
// Refused: the template is saved as the account's draft, the person is sent to the sign page, and no domain or card is made until they sign
func TestTaskCard_SendsANewJobsRulesToTheSignPage(t *testing.T) {
	t.Parallel()
	api := &quickAPI{domains: []string{"orders"}}
	h, c := quickRig(t, api)
	form := url.Values{"task": {"refunds"}, "subject": {"refund-agent"}, "limit": {"1,000"}}
	rec := postQuick(h, c, form)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/dashboard/domain-draft?back=") {
		t.Fatalf("got %d → %q, want 303 → the sign page; body %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if len(api.drafted) != 1 || api.drafted[0] != "card-refund" {
		t.Errorf("template drafts = %v, want [card-refund]", api.drafted)
	}
	if len(api.created) != 0 || len(api.issued) != 0 {
		t.Errorf("before a signature: created %v, issued %d cards", api.created, len(api.issued))
	}
	// Sent again before signing: the same draft, read again, never another.
	rec = postQuick(h, c, form)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/dashboard/domain-draft") || len(api.drafted) != 1 {
		t.Errorf("again before signing: %d → %q, drafts %v", rec.Code, rec.Header().Get("Location"), api.drafted)
	}
	// Signed: the domain is in force, and the card issues.
	api.domains, api.draft = append(api.domains, "card-refund"), ""
	rec = postQuick(h, c, form)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/cards/refund-agent-refunds" {
		t.Fatalf("after signing: %d → %q; body %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	got, _ := json.Marshal(api.issued[0])
	for _, want := range []string{`"id":"refund-agent-refunds"`, `"subject":"refund-agent"`, `"domain":"card-refund"`, `"action":"REFUND_ORDER"`, `"quantity":"sum(amount_cents)"`, `"limit":100000`, `"window":"calendar_day"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("issued card %s missing %s", got, want)
		}
	}
}

// A draft the person prepared for another domain is never replaced by a
// quick card's job rules.
func TestTaskCard_NeverReplacesAnotherDraft(t *testing.T) {
	t.Parallel()
	api := &quickAPI{draft: "invoices"}
	h, c := quickRig(t, api)
	rec := postQuick(h, c, url.Values{"task": {"refunds"}, "subject": {"refund-agent"}, "limit": {"1,000"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Other rules are waiting for your signature") {
		t.Errorf("another draft waiting: %d", rec.Code)
	}
	if len(api.drafted) != 0 || len(api.issued) != 0 {
		t.Errorf("drafted %v, issued %d", api.drafted, len(api.issued))
	}
}

func TestTaskCard_ReusesAnExistingDomain(t *testing.T) {
	t.Parallel()
	api := &quickAPI{domains: []string{"subscription-plan-change"}}
	h, c := quickRig(t, api)
	rec := postQuick(h, c, url.Values{"task": {"plan-changes"}, "subject": {"billing-agent"}, "limit": {"40"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status %d; body %s", rec.Code, rec.Body.String())
	}
	if len(api.created) != 0 || len(api.drafted) != 0 {
		t.Errorf("created %v, drafted %v, for a domain that already exists", api.created, api.drafted)
	}
	got, _ := json.Marshal(api.issued)
	if !strings.Contains(string(got), `"quantity":"count"`) || !strings.Contains(string(got), `"limit":40`) {
		t.Errorf("plan changes should be counted: %s", got)
	}
}

func TestTaskCard_RefusalsKeepTheForm(t *testing.T) {
	t.Parallel()
	api := &quickAPI{createCode: http.StatusForbidden}
	h, c := quickRig(t, api)
	rec := postQuick(h, c, url.Values{"task": {"store-credit"}, "subject": {"retention-agent"}, "limit": {"500"}})
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "limit on domains is reached") || !strings.Contains(body, `value="retention-agent"`) {
		t.Errorf("domain cap should re-render the form with the agent kept; got %d", rec.Code)
	}
	if len(api.issued) != 0 {
		t.Error("no card may be issued when its rules could not be set up")
	}
	api.createCode = http.StatusConflict
	rec = postQuick(h, c, url.Values{"task": {"store-credit"}, "subject": {"retention-agent"}, "limit": {"500"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "can&#39;t read your account&#39;s") && !strings.Contains(rec.Body.String(), "can't read your account's") {
		t.Errorf("an unknown account currency should re-render the form; got %d", rec.Code)
	}

	rec = postQuick(h, c, url.Values{"task": {"refunds"}, "subject": {"refund-agent"}, "limit": {"lots"}})
	if !strings.Contains(rec.Body.String(), "amount in euros above zero") {
		t.Error("a bad amount should be refused on the form")
	}
}

func TestCardNew_StartsFromTheJob(t *testing.T) {
	t.Parallel()
	h, c := quickRig(t, &quickAPI{domains: []string{"orders"}})
	get := func(target string) string {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	quick := get("/cards/new?subject=refund-agent")
	for _, want := range []string{`action="/cards/quick"`, "Refund orders", "Issue store credit", "Change subscription plans", `value="refund-agent"`, `href="/cards/new?advanced=1&amp;subject=refund-agent"`} {
		if !strings.Contains(quick, want) {
			t.Errorf("simple form missing %q", want)
		}
	}
	if advanced := get("/cards/new?advanced=1"); strings.Contains(advanced, `action="/cards/quick"`) {
		t.Error("?advanced=1 should open the full form")
	}
}
