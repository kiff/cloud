package handlers_test

import (
	"encoding/json"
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

// passkeyAPI stubs the API's browser passkey routes.
type passkeyAPI struct {
	mu        sync.Mutex
	adds      []string
	approvals []string
	cancels   []string
}

func (a *passkeyAPI) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/me" && r.Method == http.MethodGet:
		writeJSONForTest(w, http.StatusOK, map[string]any{"subject": "alice", "tenant_id": "t1", "tenant_slug": "alice", "account_kind": "company"})
	case r.URL.Path == "/v1/me/passkeys/browser/start":
		writeJSONForTest(w, http.StatusOK, map[string]any{"flow_id": "flow-1", "path": "email", "challenge": "c", "rp_id": "kiff.dev", "user_id": "u", "account": "t1"})
	case r.URL.Path == "/v1/me/passkeys/browser":
		var b strings.Builder
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		b.Write(buf[:n])
		a.adds = append(a.adds, b.String())
		a.approvals = append(a.approvals, r.Header.Get("KIFF-Passkey-Assertion"))
		writeJSONForTest(w, http.StatusCreated, map[string]any{"passkey": map[string]any{"id": "pk_1"}})
	case r.URL.Path == "/v1/passkeys/cancel":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.cancels = append(a.cancels, body["token"])
		if body["token"] == "good" && len(a.cancels) == 1 {
			writeJSONForTest(w, http.StatusOK, map[string]any{"cancelled": true, "name": "Mac"})
			return
		}
		writeJSONForTest(w, http.StatusNotFound, map[string]any{"error": "nothing_to_cancel"})
	default:
		writeJSONForTest(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func passkeyRig(t *testing.T, api *passkeyAPI) (http.Handler, *http.Cookie, *apiclient.Client) {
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
	return handlers.RequireSession(mgr)(dash.WithChrome(mux)), issue.Result().Cookies()[0], client
}

func postJSON(h http.Handler, cookies []*http.Cookie, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Invariant: an add is sent to the API only for the flow this browser started: the flow id in the body the page made
// (and on the passkey path signed) is the one sealed in this browser's cookie at the start. The body goes as it came.
// Category: account auth
// Attack: a page, or another browser, posts an add for a flow it didn't start (a code it saw, an id it guessed).
func TestABrowsersPasskeyAddIsSentOnlyForItsOwnFlow(t *testing.T) {
	api := &passkeyAPI{}
	h, session, _ := passkeyRig(t, api)
	// No flow started here: refused before the API.
	if rec := postJSON(h, []*http.Cookie{session}, "/dashboard/passkeys/add", `{"body":"{\"flow_id\":\"flow-1\"}","passkey":""}`); rec.Code != http.StatusConflict || len(api.adds) != 0 {
		t.Fatalf("no flow cookie: %d, %d sent", rec.Code, len(api.adds))
	}
	start := postJSON(h, []*http.Cookie{session}, "/dashboard/passkeys/start", "{}")
	if start.Code != http.StatusOK {
		t.Fatalf("start: %d %s", start.Code, start.Body.String())
	}
	var flow *http.Cookie
	for _, c := range start.Result().Cookies() {
		if c.Name == "kiff_passkey_flow" {
			flow = c
		}
	}
	if flow == nil || !flow.HttpOnly || flow.SameSite != http.SameSiteStrictMode || strings.Contains(flow.Value, "flow-1") {
		t.Fatalf("flow cookie %+v: want it sealed, HttpOnly, SameSite=Strict", flow)
	}
	// Another flow's id: refused before the API.
	if rec := postJSON(h, []*http.Cookie{session, flow}, "/dashboard/passkeys/add", `{"body":"{\"flow_id\":\"flow-2\"}","passkey":""}`); rec.Code != http.StatusConflict || len(api.adds) != 0 {
		t.Fatalf("another flow: %d, %d sent", rec.Code, len(api.adds))
	}
	// Its own: the body goes exactly as made, the approval in its header.
	body := `{"flow_id":"flow-1","code":"123456","name":"Mac"}`
	req, _ := json.Marshal(map[string]string{"body": body, "passkey": "t=x,a=y"})
	rec := postJSON(h, []*http.Cookie{session, flow}, "/dashboard/passkeys/add", string(req))
	if rec.Code != http.StatusCreated || len(api.adds) != 1 || api.adds[0] != body || api.approvals[0] != "t=x,a=y" {
		t.Fatalf("own flow: %d, sent %q with %q", rec.Code, api.adds, api.approvals)
	}
}

// Invariant: the cancel link's page removes nothing when opened; only its button's POST, with the token the page took
// from the link's fragment, removes that one held passkey, once; a link that removes nothing reads the same however it
// fails. Category: account auth. Attack: a mail scanner opening the link cancels a person's passkey; a used or wrong
// token reads differently from a right one.
func TestThePasskeyCancelPageRemovesOnlyOnItsButton(t *testing.T) {
	api := &passkeyAPI{}
	_, _, client := passkeyRig(t, api)
	h := handlers.PasskeyCancel(client, nil)
	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/passkeys/cancel", nil))
	if get.Code != http.StatusOK || len(api.cancels) != 0 || !strings.Contains(get.Body.String(), "Cancel this passkey") ||
		get.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("GET: %d, %d cancels", get.Code, len(api.cancels))
	}
	post := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/passkeys/cancel", strings.NewReader(url.Values{"token": {token}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if rec := post("good"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "The passkey is cancelled") {
		t.Fatalf("the button: %d", rec.Code)
	}
	again, wrong, empty := post("good"), post("wrong"), post("")
	if again.Code != http.StatusGone || wrong.Code != http.StatusGone || empty.Code != http.StatusGone ||
		again.Body.String() != wrong.Body.String() || wrong.Body.String() != empty.Body.String() {
		t.Fatalf("used %d, wrong %d, empty %d: want 410 alike", again.Code, wrong.Code, empty.Code)
	}
	if len(api.cancels) != 3 {
		t.Fatalf("the API was asked %d times, want 3 (an empty token isn't sent)", len(api.cancels))
	}
}
