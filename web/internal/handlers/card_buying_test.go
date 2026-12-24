package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
)

// cardPages are a signed-in owner's GET and POST of the dashboard over the API at url.
func cardPages(t *testing.T, api *httptest.Server) (get, post func(path string) (code int, said string)) {
	t.Helper()
	client, err := apiclient.NewSessionAwareWithTransport(api.URL, 0, api.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	dash := handlers.NewDashboardHandler(client, mgr, handlers.StaticBearerSource(), nil)
	mux := http.NewServeMux()
	dash.Register(mux)
	h := handlers.RequireSession(mgr)(dash.WithChrome(mux))
	issued := httptest.NewRecorder()
	_ = mgr.Issue(issued, session.Session{Subject: "owner", Bearer: "synthetic-person", ExpiresAt: time.Now().Add(time.Hour)})
	cookie := issued.Result().Cookies()[0]
	do := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	return func(path string) (int, string) { w := do(http.MethodGet, path); return w.Code, w.Body.String() },
		func(path string) (int, string) {
			w := do(http.MethodPost, path)
			return w.Code, w.Header().Get("Location")
		}
}

// The page behind the email of a purchase a Card made: one press has it ask every time, a Card that buys nothing by itself
// has no such page, and one that was stopped says so and by whom.
func TestAnOwnerHasACardAskBeforeEveryPurchase(t *testing.T) {
	buying, stops, alone := `{"stopped":false}`, 0, true
	card := apiclient.Mandate{ID: "card", Subject: "worker", Domain: "gateway", Active: true, Changeable: true, OnExceed: "owner", Grants: []apiclient.MandateGrant{{Action: "pay"}}}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/me":
			writeJSONForTest(w, 200, map[string]any{"member_role": "admin", "account_kind": "tools", "capabilities": []string{"cards.manage"}})
		case "GET /v1/me/mandates":
			writeJSONForTest(w, 200, map[string]any{"mandates": []apiclient.Mandate{card}})
		case "GET /v1/me/mandates/card/buying":
			if !alone {
				http.Error(w, `{"error":"no Card in force by that id buys by itself"}`, 404)
				return
			}
			_, _ = w.Write([]byte(buying))
		case "POST /v1/me/mandates/card/buying/stop":
			stops++
			buying = `{"stopped":true,"by_owner":true}`
			_, _ = w.Write([]byte(`{}`))
		default:
			writeJSONForTest(w, 200, map[string]any{})
		}
	}))
	defer api.Close()
	get, post := cardPages(t, api)
	if code, page := get("/cards/card/buying"); code != 200 || !strings.Contains(page, "Ask me every time") || !strings.Contains(page, "worker buys without asking you today") {
		t.Fatalf("%d %s", code, page)
	}
	if code, to := post("/cards/card/buying"); code != http.StatusSeeOther || to != "/cards/card/buying" || stops != 1 {
		t.Fatalf("%d to %q, %d stops", code, to, stops)
	}
	if _, page := get("/cards/card/buying"); !strings.Contains(page, "It asks you before every purchase") || !strings.Contains(page, "You stopped worker") || strings.Contains(page, "Ask me every time") {
		t.Errorf("stopped: %s", page)
	}
	buying = `{"stopped":true,"by_owner":false}`
	if _, page := get("/cards/card/buying"); !strings.Contains(page, "KIFF stopped it") {
		t.Errorf("stopped by KIFF: %s", page)
	}
	alone = false
	if code, _ := get("/cards/card/buying"); code != http.StatusSeeOther {
		t.Errorf("a Card that asks each time: %d", code)
	}
}
