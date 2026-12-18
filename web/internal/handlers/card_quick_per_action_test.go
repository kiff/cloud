package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// Reviews on: a quick update of an existing Card changes its daily
// limit and reissues every grant unchanged: each state scope and each
// per-action limit, including a second, tighter grant for the same
// action.
func TestQuickReissueKeepsEveryGrant(t *testing.T) {
	for _, grants := range [][]apiclient.MandateGrant{
		{{Action: "REFUND_ORDER", EntityStates: []string{"PAID"},
			PerActionMax: []apiclient.MandatePerAction{{Quantity: "sum(amount_cents)", Max: 50000}}}},
		{
			{Action: "REFUND_ORDER", EntityStates: []string{"DISPUTED"}, PerActionMax: []apiclient.MandatePerAction{{Quantity: "sum(amount_cents)", Max: 50000}}},
			{Action: "REFUND_ORDER", EntityStates: []string{"PAID"}, PerActionMax: []apiclient.MandatePerAction{{Quantity: "sum(amount_cents)", Max: 10000}}},
		},
	} {
		quickReissueKeeps(t, grants)
	}
}

func quickReissueKeeps(t *testing.T, grants []apiclient.MandateGrant) {
	t.Helper()
	card := apiclient.Mandate{ID: "refund-agent-refunds", Subject: "refund-agent", Domain: "card-refund", Revision: 5,
		Grants:     grants,
		Aggregates: []apiclient.MandateAggregate{{Quantity: "sum(amount_cents)", Limit: 100000, Window: "calendar_day"}}}
	posted := make(chan apiclient.IssueMandateRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me/domains":
			_ = json.NewEncoder(w).Encode(map[string]any{"domains": []map[string]string{{"name": "card-refund"}}})
		case r.Method == "GET" && r.URL.Path == "/v1/me/mandates":
			_ = json.NewEncoder(w).Encode(map[string]any{"mandates": kiffServes(time.Now(), card)})
		case r.Method == "POST" && r.URL.Path == "/v1/me/mandates":
			var req apiclient.IssueMandateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			// As KIFF: a change made from another revision is refused.
			if req.ExpectedRevision == nil || *req.ExpectedRevision != card.Revision {
				w.WriteHeader(http.StatusPreconditionFailed)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "mandate: moved on", "code": "card_revised"})
				return
			}
			posted <- req
			_ = json.NewEncoder(w).Encode(map[string]string{"id": req.ID, "subject": req.Subject})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	api, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	mux := http.NewServeMux()
	handlers.NewDashboardHandler(api, mgr, handlers.StaticBearerSource(), nil).Register(mux)
	issue := httptest.NewRecorder()
	if err := mgr.Issue(issue, session.Session{Subject: "alice", Bearer: "b", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	h, ck := handlers.RequireSession(mgr)(mux), issue.Result().Cookies()[0]
	form := url.Values{"task": {"refunds"}, "subject": {"refund-agent"}, "limit": {"2000"}}
	// The page as it opened posts back the Cards it read.
	req := httptest.NewRequest(http.MethodGet, "/cards/new", nil)
	req.AddCookie(ck)
	page := httptest.NewRecorder()
	h.ServeHTTP(page, req)
	form.Set("seen", hiddenValue(t, page.Body.String(), "seen"))
	// Posted with an older revision, as a page opened before a change: 412.
	stale := url.Values{"seen": {"refund-agent-refunds=4"}}
	for k, v := range form {
		if k != "seen" {
			stale[k] = v
		}
	}
	if rec := postQuick(h, ck, stale); !strings.Contains(rec.Body.String(), "changed since this page opened") {
		t.Fatalf("a stale quick form: %d", rec.Code)
	}
	rec := postQuick(h, ck, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	select {
	case got := <-posted:
		if got.ID != card.ID {
			t.Fatalf("expected the existing Card to be updated, got %q", got.ID)
		}
		if got.ExpectedRevision == nil || *got.ExpectedRevision != 5 {
			t.Fatalf("expected_revision = %v, want the listed Card's 5", got.ExpectedRevision)
		}
		if !reflect.DeepEqual(got.Grants, grants) {
			t.Fatalf("quick update changed the grants:\nbefore %+v\nafter  %+v", grants, got.Grants)
		}
	default:
		t.Fatal("no issue request")
	}
}

// A KIFF from before changeable serves no such key: the quick form then
// can't tell a Card in force from one that can't be changed, and would
// issue a second Card (<id>-2) beside the one in force. It refuses instead,
// and issues nothing.
func TestQuickFormRefusesWithoutChangeable(t *testing.T) {
	card := apiclient.Mandate{ID: "refund-agent-refunds", Subject: "refund-agent", Domain: "card-refund", Active: true,
		Grants:     []apiclient.MandateGrant{{Action: "REFUND_ORDER"}},
		Aggregates: []apiclient.MandateAggregate{{Quantity: "sum(amount_cents)", Limit: 100000, Window: "calendar_day"}}}
	raw, err := json.Marshal(card)
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]any
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "changeable")
	delete(old, "revision")
	posted := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/me/domains":
			_ = json.NewEncoder(w).Encode(map[string]any{"domains": []map[string]string{{"name": "card-refund"}}})
		case r.Method == "GET" && r.URL.Path == "/v1/me/mandates":
			_ = json.NewEncoder(w).Encode(map[string]any{"mandates": []map[string]any{old}})
		case r.Method == "POST" && r.URL.Path == "/v1/me/mandates":
			posted <- struct{}{}
			http.Error(w, "unexpected", http.StatusTeapot)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	api, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	mux := http.NewServeMux()
	handlers.NewDashboardHandler(api, mgr, handlers.StaticBearerSource(), nil).Register(mux)
	issue := httptest.NewRecorder()
	if err := mgr.Issue(issue, session.Session{Subject: "alice", Bearer: "b", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	rec := postQuick(handlers.RequireSession(mgr)(mux), issue.Result().Cookies()[0], url.Values{"task": {"refunds"}, "subject": {"refund-agent"}, "limit": {"2000"}})
	select {
	case <-posted:
		t.Fatal("a Card was issued against a KIFF that doesn't serve changeable")
	default:
	}
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("the form went through (status %d)", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "could not be chosen safely") {
		t.Fatalf("no refusal line in the form; body=%s", rec.Body.String())
	}
}

// The client notes whether KIFF's answer carried changeable at all.
func TestMandateNotesChangeableServed(t *testing.T) {
	for _, c := range []struct {
		body string
		want bool
	}{
		{`{"id":"c1","changeable":true}`, true},
		{`{"id":"c1","changeable":false}`, true},
		{`{"id":"c1"}`, false},
	} {
		var m apiclient.Mandate
		if err := json.Unmarshal([]byte(c.body), &m); err != nil {
			t.Fatal(err)
		}
		if m.ID != "c1" || m.ChangeableServed != c.want {
			t.Errorf("%s: served %t, want %t", c.body, m.ChangeableServed, c.want)
		}
	}
}
