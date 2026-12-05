package handlers_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// moneyAPI is the API as the console's money writes and the tenant page see
// it: each write's path, body and approval as they arrived.
type moneyAPI struct {
	mu       sync.Mutex
	writes   []string // "<path> <body> <approval>"
	answer   int
	answered string
	me       string // the operator's /v1/me; "" answers 500
	rate     string // GET .../discount: "" answers 404 (rates off)
}

func (a *moneyAPI) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/me":
			if a.me == "" {
				http.Error(w, "down", http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, a.me)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ops/overview":
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ops/tenants/ten-abc":
			_, _ = io.WriteString(w, `{"tenant":{"id":"ten-abc","slug":"abc","status":"active","plan":"solo"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ops/tenants/ten-abc/discount":
			if a.rate == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, a.rate)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/ops/tenants/ten-abc/"):
			body, _ := io.ReadAll(r.Body)
			a.mu.Lock()
			a.writes = append(a.writes, r.URL.RequestURI()+" "+string(body)+" "+r.Header.Get("KIFF-Passkey-Assertion"))
			code, answer := a.answer, a.answered
			a.mu.Unlock()
			if code == 0 {
				code, answer = http.StatusOK, `{}`
			}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, answer)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A money write reaches the API at its own path with the body exactly as
// the operator's passkey signed it, byte for byte, and the approval as it
// came; the console makes neither. Then it goes back to the tenant, saying
// what happened.
func TestOpsMoney_SendsTheSignedBodyAndApprovalAsTheyAre(t *testing.T) {
	t.Parallel()
	api := &moneyAPI{}
	mgr := newOnboardingTestSessionManager(t)
	gated := newOpsSupportMux(t, api.start(t), mgr)
	for _, c := range []struct{ route, api, body string }{
		{"bonus", "/v1/ops/tenants/ten-abc/bonus", `{"credits":500,"reason":"a tester's top-up"}`},
		{"discount", "/v1/ops/tenants/ten-abc/discount", `{"rate":20,"covers":"both","ends_on":"2027-06-30","why":"nonprofit","reason":"r"}`},
		{"discount/end", "/v1/ops/tenants/ten-abc/discount/end", `{"discount":"disc_1",  "reason":"spaced as signed"}`},
		{"plan", "/v1/ops/tenants/ten-abc/plan", `{"plan":"team","reason":"upgraded to a paid pilot"}`},
	} {
		api.mu.Lock()
		api.writes = nil
		api.mu.Unlock()
		rec := opsPost(t, gated, mgr, "/ops/tenants/ten-abc/money/"+c.route, url.Values{
			"body": {c.body}, "passkey": {"t=2026-12-04T18:00:00Z,a=e30"},
			// A form's own fields never reach the API.
			"credits": {"99999"}, "reason": {"not this"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/ops/tenants/ten-abc?money=done" {
			t.Fatalf("%s: %d %q", c.route, rec.Code, rec.Header().Get("Location"))
		}
		api.mu.Lock()
		got := append([]string(nil), api.writes...)
		api.mu.Unlock()
		if want := c.api + " " + c.body + " t=2026-12-04T18:00:00Z,a=e30"; len(got) != 1 || got[0] != want {
			t.Fatalf("%s: the API got %q, want %q", c.route, got, want)
		}
	}
}

// Without an approval, or with a body that isn't one JSON value, nothing is
// sent. The API's refusals come back as what they are.
func TestOpsMoney_RefusalsSendNothingAndSaySo(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	for name, form := range map[string]url.Values{
		"no approval":  {"body": {`{"credits":5,"reason":"r"}`}},
		"no body":      {"passkey": {"t=x,a=e30"}},
		"not JSON":     {"body": {`credits=5`}, "passkey": {"t=x,a=e30"}},
		"a huge body":  {"body": {`"` + strings.Repeat("x", 5000) + `"`}, "passkey": {"t=x,a=e30"}},
		"the old form": {"credits": {"500"}, "reason": {"r"}},
	} {
		api := &moneyAPI{}
		rec := opsPost(t, newOpsSupportMux(t, api.start(t), mgr), mgr, "/ops/tenants/ten-abc/money/bonus", form)
		if rec.Header().Get("Location") != "/ops/tenants/ten-abc?money=passkey" || len(api.writes) != 0 {
			t.Errorf("%s: %q, sent %q", name, rec.Header().Get("Location"), api.writes)
		}
	}
	for want, answer := range map[string]struct {
		code int
		body string
	}{
		"passkey": {http.StatusForbidden, `{"error":"passkey_required","message":"m"}`},
		"refused": {http.StatusConflict, `{"error":"rate_open"}`},
		"failed":  {http.StatusInternalServerError, `{}`},
	} {
		api := &moneyAPI{answer: answer.code, answered: answer.body}
		rec := opsPost(t, newOpsSupportMux(t, api.start(t), mgr), mgr, "/ops/tenants/ten-abc/money/discount", url.Values{"body": {`{}`}, "passkey": {"t=x,a=e30"}})
		if rec.Header().Get("Location") != "/ops/tenants/ten-abc?money="+want {
			t.Errorf("%d: %q, want %s", answer.code, rec.Header().Get("Location"), want)
		}
	}
	// The old routes are gone: a form without the passkey step can't reach
	// the API.
	for path, form := range map[string]url.Values{
		"/ops/tenants/ten-abc/bonus":               {"credits": {"500"}, "reason": {"r"}},
		"/ops/tenants/ten-abc/plan":                {"plan": {"team"}, "reason": {"r"}},
		"/ops/tenants/ten-abc/store-billing/reset": {"confirm": {"ten-abc"}, "reason": {"r"}},
	} {
		api := &moneyAPI{}
		rec := opsPost(t, newOpsSupportMux(t, api.start(t), mgr), mgr, path, form)
		if rec.Code == http.StatusSeeOther || rec.Code == http.StatusOK || len(api.writes) != 0 {
			t.Fatalf("old route %s: %d %q", path, rec.Code, api.writes)
		}
	}
}

// Reset store billing is a money write too: the signed body and the approval
// go to the API as they came, and the page shows the account read back.
// Without an approval nothing is sent, and the page says why.
func TestOpsMoney_StoreResetSendsTheApprovalAndShowsTheReadBack(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	body := `{"confirm":"ten-abc","reason":"App Review's account after the TestFlight Solo"}`
	api := &moneyAPI{answer: http.StatusOK, answered: `{"id":"ten-abc","plan":"","trial":"not_started","apple_reset":true,"reset_at":"2026-12-05T00:20:00Z"}`}
	rec := opsPost(t, newOpsSupportMux(t, api.start(t), mgr), mgr, "/ops/tenants/ten-abc/money/store-billing/reset", url.Values{
		"body": {body}, "passkey": {"t=2026-12-04T18:00:00Z,a=e30"}, "confirm": {"not this"},
	})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Nothing was reset") {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body.String())
	}
	api.mu.Lock()
	got := append([]string(nil), api.writes...)
	api.mu.Unlock()
	if want := "/v1/ops/tenants/ten-abc/store-billing/reset " + body + " t=2026-12-04T18:00:00Z,a=e30"; len(got) != 1 || got[0] != want {
		t.Fatalf("the API got %q, want %q", got, want)
	}

	for name, c := range map[string]struct {
		form   url.Values
		answer int
		said   string
	}{
		"no approval":      {url.Values{"confirm": {"ten-abc"}, "reason": {"r"}}, 0, "it needs an approval with your own passkey"},
		"approval refused": {url.Values{"body": {body}, "passkey": {"t=x,a=e30"}}, http.StatusForbidden, "it needs a fresh approval with your own passkey"},
	} {
		api := &moneyAPI{answer: c.answer, answered: `{"error":"passkey_required","message":"m"}`}
		rec := opsPost(t, newOpsSupportMux(t, api.start(t), mgr), mgr, "/ops/tenants/ten-abc/money/store-billing/reset", c.form)
		if !strings.Contains(rec.Body.String(), "Nothing was reset") || !strings.Contains(rec.Body.String(), c.said) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if name == "no approval" && len(api.writes) != 0 {
			t.Errorf("no approval: sent %q", api.writes)
		}
	}
}

// The tenant page's money forms sign the API's own path under the
// operator's own account; with no account read, none is offered. The rate
// block follows the API: off, none (the set form), or one (the end form).
func TestOpsMoney_TheTenantPageOffersWhatCanBeApproved(t *testing.T) {
	t.Parallel()
	mgr := newOnboardingTestSessionManager(t)
	page := func(api *moneyAPI, path string) string {
		return opsGet(t, newOpsSupportMux(t, api.start(t), mgr), mgr, path)
	}
	body := page(&moneyAPI{me: `{"tenant_id":"ten-op"}`}, "/ops/tenants/ten-abc")
	for _, want := range []string{
		`src="/static/js/ops-passkey.js"`,
		`action="/ops/tenants/ten-abc/money/bonus"`,
		`data-api-path="/v1/ops/tenants/ten-abc/bonus"`,
		`data-operator-tenant="ten-op"`,
		`data-body="credits:int,reason"`,
		`action="/ops/tenants/ten-abc/money/plan"`,
		`data-api-path="/v1/ops/tenants/ten-abc/plan"`,
		`data-body="plan,reason"`,
		`action="/ops/tenants/ten-abc/money/store-billing/reset"`,
		`data-api-path="/v1/ops/tenants/ten-abc/store-billing/reset"`,
		`data-body="confirm,reason"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(body, "money/discount") {
		t.Fatal("rates offered while they're off")
	}

	body = page(&moneyAPI{me: `{"tenant_id":"ten-op"}`, rate: `{"discount":null}`}, "/ops/tenants/ten-abc?money=passkey")
	for _, want := range []string{
		`data-api-path="/v1/ops/tenants/ten-abc/discount"`,
		`data-body="rate:int,covers,ends_on,why,reason"`,
		`<option value="50">50%</option>`,
		"Not done: it needs a fresh approval with your own passkey",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("no rate: missing %q", want)
		}
	}
	if strings.Contains(body, `value="55"`) || strings.Contains(body, "discount/end") {
		t.Fatal("no rate: offers more than 5–50% or an end")
	}

	body = page(&moneyAPI{me: `{"tenant_id":"ten-op"}`, rate: `{"discount":{"id":"disc_1","rate":20,"covers":"both","starts_at":"2026-12-04T10:00:00Z","ends_at":"2027-07-01T00:00:00Z","why":"nonprofit","set_by":"alice","coupon":"coup_1"}}`}, "/ops/tenants/ten-abc")
	for _, want := range []string{
		"20% off the plan and task packs, until 30 June 2027",
		`data-api-path="/v1/ops/tenants/ten-abc/discount/end"`,
		`name="discount" value="disc_1"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("a rate: missing %q", want)
		}
	}
	if strings.Contains(body, `data-body="rate:int`) {
		t.Fatal("a rate: offers a second")
	}

	body = page(&moneyAPI{rate: `{"discount":null}`}, "/ops/tenants/ten-abc")
	if strings.Contains(body, "data-kiff-money") || !strings.Contains(body, "Your own account can't be read") ||
		!strings.Contains(body, "The plan can't be changed here now.") || !strings.Contains(body, "Store billing can't be reset here now.") {
		t.Fatal("no operator account: money forms offered")
	}
	if strings.Contains(body, `name="plan"`) || strings.Contains(body, `name="confirm"`) {
		t.Fatal("no operator account: the plan or reset form is still there")
	}
}
