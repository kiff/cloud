package handlers_test

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
	"github.com/kiff/cloud/web/internal/session"
	"github.com/kiff/cloud/web/internal/words"
)

// upgradeAPI fakes KIFF's API for /upgrade: the person's accounts, GET
// /v1/me for the selected one, GET /v1/offering answering one of the
// offering contracts, and the checkout.
type upgradeAPI struct {
	mu        sync.Mutex
	accounts  []string // the person's active accounts; t_1 and t_2 when nil
	calls     []string // each call's path, but the accounts read
	tenants   []string // the account each checkout was for
	offering  string   // a file in testdata/offering
	caps      []string // the person's capabilities
	langs     []string // the lang each offering read asked for
	checkouts []map[string]string
	checkout  string // the address the checkout answers; Stripe's when ""
	current   string // the plan KIFF has the account on, when set: the offering's own otherwise
	answer    []byte // the offering answered instead of the file's, when set
}

func (a *upgradeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.URL.Path != "/v1/me/memberships" {
		a.calls = append(a.calls, r.URL.Path)
	}
	names := map[string]string{"t_1": "Ana's tafs", "t_2": "Bo's shop"}
	switch r.URL.Path {
	case "/v1/me/memberships":
		accounts := a.accounts
		if accounts == nil {
			accounts = []string{"t_1", "t_2"}
		}
		var ms []map[string]string
		for _, id := range accounts {
			ms = append(ms, map[string]string{"tenant_id": id, "account": names[id], "role": "owner", "status": "active"})
		}
		writeJSONForTest(w, 200, map[string]any{"memberships": ms})
	case "/v1/me":
		tenant := r.Header.Get(apiclient.TenantHeader)
		writeJSONForTest(w, 200, map[string]any{"subject": "owner", "email": "ana@example.com", "tenant_id": tenant,
			"tenant_slug": tenant, "tenant_display_name": names[tenant], "capabilities": a.caps})
	case "/v1/offering":
		if r.URL.Query().Get("channel") != "web" {
			writeJSONForTest(w, 400, map[string]string{"error": "channel"})
			return
		}
		a.langs = append(a.langs, r.URL.Query().Get("lang"))
		var contract struct {
			Answer json.RawMessage `json:"answer"`
		}
		b, err := os.ReadFile(filepath.Join("testdata", "offering", a.offering))
		if a.answer != nil {
			b, err = []byte(`{"answer":{}}`), nil
		}
		if err != nil || json.Unmarshal(b, &contract) != nil {
			writeJSONForTest(w, 500, map[string]string{"error": "fixture"})
			return
		}
		answer := []byte(contract.Answer)
		if a.answer != nil {
			answer = a.answer
		}
		if a.current != "" {
			var o map[string]any
			_ = json.Unmarshal(answer, &o)
			items, _ := o["items"].([]any)
			for _, it := range items {
				if m, ok := it.(map[string]any); ok && m["kind"] == "plan" {
					m["current"] = m["id"] == a.current
				}
			}
			answer, _ = json.Marshal(o)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(answer)
	case "/v1/me/billing/checkout":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.checkouts = append(a.checkouts, body)
		a.tenants = append(a.tenants, r.Header.Get(apiclient.TenantHeader))
		dest := a.checkout
		if dest == "" {
			dest = "https://checkout.stripe.com/c/pay/cs_test_upgrade"
		}
		writeJSONForTest(w, 200, map[string]string{"url": dest})
	default:
		writeJSONForTest(w, 404, map[string]string{"error": "not found"})
	}
}

func (a *upgradeAPI) asked() []map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]map[string]string(nil), a.checkouts...)
}

var managerCaps = []string{"read", "billing.manage"}

// upgradeServer is /upgrade as the server mounts it: the same-origin check,
// the parameters kept, the session required, the account selected. The
// cookie is a session on t_1; upgradeSession makes others.
func upgradeServer(t *testing.T, api http.Handler) (http.Handler, *session.Manager, *http.Cookie) {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	client, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	mgr := newTestSessionManager(t)
	mux := http.NewServeMux()
	handlers.NewUpgradeHandler(client, mgr, handlers.StaticBearerSource(), nil).Register(mux)
	outer := http.NewServeMux()
	accounts := handlers.NewAccountsHandler(client, mgr, handlers.StaticBearerSource(), nil)
	gated := handlers.UpgradeQuery(handlers.RequireSession(mgr)(accounts.SelectTenant(mux)))
	for _, p := range handlers.UpgradeRoutes {
		outer.Handle(p, gated)
	}
	return handlers.SameOriginOnly(outer), mgr, upgradeSession(t, mgr, "t_1")
}

// upgradeSession is a session cookie with tenant selected.
func upgradeSession(t *testing.T, mgr *session.Manager, tenant string) *http.Cookie {
	t.Helper()
	signed := httptest.NewRecorder()
	if err := mgr.Issue(signed, session.Session{Subject: "owner", Bearer: "person-bearer", Tenant: tenant, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	return signed.Result().Cookies()[0]
}

// called is the API calls made since n were.
func (a *upgradeAPI) called(n int) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.calls[n:]...)
}

func upgradeGet(h http.Handler, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://app.kiff.dev"+target, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// upgradePost posts a Buy, for t_1 unless form names an account.
func upgradePost(h http.Handler, form url.Values, site string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	if _, ok := form["tenant"]; !ok {
		form = cloneValues(form)
		form.Set("tenant", "t_1")
	}
	return upgradePostTo(h, "/upgrade/buy", form, site, cookies...)
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

// upgradePostTo posts form, as it is, to target.
func upgradePostTo(h http.Handler, target string, form url.Values, site string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://app.kiff.dev"+target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// buyFor is the hidden field a Buy for id posts.
func buyFor(id string) string { return `name="item" value="` + id + `"` }

// Signed out, /upgrade signs in and comes back with its own parameters and
// nothing else: no address to go to afterwards is ever carried.
func TestUpgradeSignedOutSignsInAndComesBackWithItsParams(t *testing.T) {
	h, _, _ := upgradeServer(t, &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps})
	rr := upgradeGet(h, "/upgrade?plan=solo_plus&lang=de&from=windows&next=https%3A%2F%2Fevil.example&return=%2F%2Fevil.example&redirect_uri=https%3A%2F%2Fevil.example&paid=gold")
	want := "/sign-in?next=" + url.QueryEscape("/upgrade?from=windows&lang=de&plan=solo_plus")
	if rr.Code != http.StatusFound || rr.Header().Get("Location") != want {
		t.Fatalf("signed out: %d %q, want %q", rr.Code, rr.Header().Get("Location"), want)
	}
	rr = upgradeGet(h, "/upgrade?lang=xx&from=mac&plan=%2F%2Fevil")
	if want := "/sign-in?next=" + url.QueryEscape("/upgrade"); rr.Header().Get("Location") != want {
		t.Fatalf("signed out, nothing allowed: %q, want %q", rr.Header().Get("Location"), want)
	}
	// A Buy posted while signed out signs in and comes back to the page,
	// with the language and app its address kept, cleaned as the page's
	// own parameters are, and nothing else: never the Buy, the item, or
	// another address.
	for target, want := range map[string]string{
		"/upgrade/buy":                      "/upgrade",
		"/upgrade/buy?from=windows&lang=de": "/upgrade?from=windows&lang=de",
		"/upgrade/buy?lang=de&from=windows&plan=solo&pack=credits-500&paid=plan&item=solo&next=https%3A%2F%2Fevil.example&tenant=t_2": "/upgrade?from=windows&lang=de",
		"/upgrade/buy?lang=xx&from=%2F%2Fevil.example&next=%2F%2Fevil.example":                                                        "/upgrade",
	} {
		rr = upgradePostTo(h, target, url.Values{"item": {"solo"}, "tenant": {"t_1"}, "lang": {"fr"}}, "same-origin")
		if rr.Code != http.StatusFound || rr.Header().Get("Location") != "/sign-in?next="+url.QueryEscape(want) {
			t.Errorf("signed-out buy at %s: %d %q, want next=%s", target, rr.Code, rr.Header().Get("Location"), want)
		}
	}
	// Signed in again, the Buy's address opened with GET goes to the page
	// with the same, and buys nothing.
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	rr = upgradeGet(h, "/upgrade/buy?from=windows&lang=de&item=solo&plan=solo&next=%2F%2Fevil.example", cookie)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?from=windows&lang=de" || len(api.asked()) != 0 {
		t.Fatalf("GET of the Buy's address: %d %q %v", rr.Code, rr.Header().Get("Location"), api.asked())
	}
}

// Each web offering draws Buy only where it says buy, the lines it carries
// in place of buttons, packs only when it lists them, and always the account
// that pays.
func TestUpgradeRendersEachOffering(t *testing.T) {
	en := words.UpgradeIn("en")
	cases := []struct {
		file            string
		buys, noBuys    []string
		has, hasNot     []string
		packs, yourPlan bool
	}{
		{
			file:   "kiff-offering-web.json",
			buys:   []string{"credits-500", "credits-1500"},
			noBuys: []string{"solo", "solo_plus", "solo_max", "credits-5000"},
			has: []string{"Cancel your current plan in the billing portal.", en.CurrentPlan, "Packs of credits",
				"For when a month runs out, on any Solo plan.", "€22.98 per 1,000", "€24.98 per 1,000", "€149", "a month, VAT included",
				"500 credits a month for your tafs&#39; runs", en.WhatYouGet, "Best value", "Renews monthly until you cancel"},
			hasNot: []string{"Your plan is billed by Google Play"},
			packs:  true, yourPlan: true,
		},
		{
			file:   "kiff-offering-web-no-plan.json",
			buys:   []string{"solo", "solo_plus", "solo_max"},
			noBuys: []string{"credits-500"},
			has:    []string{en.Choose("Solo Plus"), en.NoneYet, "Renews monthly"},
			hasNot: []string{"Cancel your current plan", en.CurrentPlan, `id="packs-h"`},
		},
		{
			file:   "kiff-offering-web-billed-elsewhere.json",
			buys:   []string{"credits-500", "credits-1500"},
			noBuys: []string{"solo", "solo_plus", "solo_max", "credits-5000"},
			has:    []string{"Your plan is billed by Google Play. Change it in the tafs app on Android.", en.CurrentPlan, `id="packs-h"`},
			hasNot: []string{"Cancel your current plan"},
			packs:  true,
		},
		{
			file:   "kiff-offering-none.json",
			noBuys: []string{"solo", "solo_plus", "credits-500"},
			has:    []string{"Nothing can be bought here right now. Your plan and credits keep working."},
			hasNot: []string{`id="packs-h"`, "up-plans", en.CurrentPlan},
		},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			api := &upgradeAPI{offering: c.file, caps: managerCaps}
			h, _, cookie := upgradeServer(t, api)
			rr := upgradeGet(h, "/upgrade", cookie)
			body := rr.Body.String()
			if rr.Code != http.StatusOK {
				t.Fatalf("%d: %s", rr.Code, body)
			}
			for _, id := range c.buys {
				if !strings.Contains(body, buyFor(id)) {
					t.Errorf("no Buy for %s", id)
				}
			}
			for _, id := range c.noBuys {
				if strings.Contains(body, buyFor(id)) {
					t.Errorf("a Buy for %s, which the offering doesn't sell here", id)
				}
			}
			for _, s := range append(c.has, "ana@example.com", "Ana&#39;s tafs", en.SignedIn("ana@example.com"), en.ManagesBilling, en.CompanyTitle, en.CompanySetup) {
				if !strings.Contains(body, s) {
					t.Errorf("missing %q", s)
				}
			}
			for _, s := range c.hasNot {
				if strings.Contains(body, s) {
					t.Errorf("unexpected %q", s)
				}
			}
			// The account that pays is named before any Buy.
			if i, j := strings.Index(body, "Ana&#39;s tafs"), strings.Index(body, `action="/upgrade/buy"`); j >= 0 && (i < 0 || i > j) {
				t.Errorf("the paying account comes after a Buy (%d, %d)", i, j)
			}
			if got := api.langs; len(got) != 1 || got[0] != "en" {
				t.Errorf("offering asked in %v", got)
			}
		})
	}
}

// Someone who doesn't manage the account's billing sees the plans and the
// line that says who can change them, and no Buy.
func TestUpgradeNonManagerSeesNoBuy(t *testing.T) {
	for _, file := range []string{"kiff-offering-web.json", "kiff-offering-web-no-plan.json"} {
		h, _, cookie := upgradeServer(t, &upgradeAPI{offering: file, caps: []string{"read", "holds.answer"}})
		body := upgradeGet(h, "/upgrade", cookie).Body.String()
		en := words.UpgradeIn("en")
		if strings.Contains(body, "/upgrade/buy") || strings.Contains(body, `name="item"`) || strings.Contains(body, "/dashboard/checkout") {
			t.Errorf("%s: a Buy for someone who doesn't manage billing", file)
		}
		if !strings.Contains(body, en.BillingOnly) || !strings.Contains(body, "Solo Plus") {
			t.Errorf("%s: no plans or no billing line", file)
		}
		if strings.Contains(body, en.ManagesBilling) {
			t.Errorf("%s: says the person manages billing", file)
		}
	}
}

// Parameters the page doesn't know, or values it doesn't allow, change
// nothing: no plan is preselected, the page speaks the browser's language,
// and there's no app link.
func TestUpgradeIgnoresUnknownParams(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	rr := upgradeGet(h, "/upgrade?plan=gold&pack=credits-500&lang=xx&from=windows%20&next=https%3A%2F%2Fevil.example&return=https%3A%2F%2Fevil.example&redirect=%2F%2Fevil.example&continue=https%3A%2F%2Fevil.example", cookie)
	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("%d", rr.Code)
	}
	for _, bad := range []string{"evil.example", "tafs://", "autofocus", "gold", `class="up-pack up-pack-on"`} {
		if strings.Contains(body, bad) {
			t.Errorf("unexpected %q", bad)
		}
	}
	if !strings.Contains(body, `<html lang="en"`) {
		t.Error("not English")
	}
	// The featured plan is the one the page opens on.
	if !strings.Contains(body, `id="plan-solo_plus" aria-label="Solo Plus" class="up-plan up-plan-on"`) {
		t.Error("the featured plan isn't the selected one")
	}
	// A listed plan is preselected and focused; it is not bought.
	body = upgradeGet(h, "/upgrade?plan=solo_max", cookie).Body.String()
	if !strings.Contains(body, `id="plan-solo_max" aria-label="Solo Max" class="up-plan up-plan-on"`) || strings.Count(body, "autofocus") != 1 {
		t.Error("?plan=solo_max isn't preselected and focused")
	}
	if len(api.asked()) != 0 {
		t.Fatalf("a page view opened a checkout: %v", api.asked())
	}
}

// from=windows, and only that, shows the fixed link that opens the app;
// elsewhere the paid page says to go back to the app.
func TestUpgradeWindowsAppLink(t *testing.T) {
	h, _, cookie := upgradeServer(t, &upgradeAPI{offering: "kiff-offering-web.json", caps: managerCaps})
	en := words.UpgradeIn("en")
	body := upgradeGet(h, "/upgrade?from=windows", cookie).Body.String()
	if !strings.Contains(body, `href="tafs://upgrade/done"`) || strings.Contains(body, `href="tafs://"`) || !strings.Contains(body, en.Back) {
		t.Error("from=windows: no done link back to the app")
	}
	// The paid page's link is exactly the done link, whatever was paid for
	// or typed: no paid=, no item, no query.
	for _, target := range []string{"/upgrade?from=windows&paid=plan", "/upgrade?from=windows&paid=pack&plan=solo_plus&pack=credits-1500"} {
		body = upgradeGet(h, target, cookie).Body.String()
		if !strings.Contains(body, `<a class="up-btn up-btn-main" href="tafs://upgrade/done">`+en.OpenTafs+`</a>`) || strings.Contains(body, en.GoBackApp) {
			t.Errorf("%s: no Open tafs button on the done link", target)
		}
		if strings.Contains(body, `href="tafs://"`) || strings.Contains(body, "tafs://upgrade/done?") || strings.Contains(body, "tafs://upgrade/done/") {
			t.Errorf("%s: another app link", target)
		}
	}
	for _, from := range []string{"mac", "linux", "Windows", "windows%2F%2Fevil", "tafs%3A%2F%2Fevil", ""} {
		body := upgradeGet(h, "/upgrade?paid=plan&from="+from, cookie).Body.String()
		if strings.Contains(body, "tafs://") {
			t.Errorf("from=%s: an app link", from)
		}
		if !strings.Contains(body, en.GoBackApp) {
			t.Errorf("from=%s: no line to go back to the app", from)
		}
	}
}

// A Buy is a same-origin POST of the offering id; KIFF's checkout is asked
// for that id as the offering names it, and the browser goes to Stripe.
func TestUpgradeBuyPostsTheOfferingID(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)

	// From another site, or a sibling subdomain: refused before anything.
	for _, site := range []string{"cross-site", "same-site"} {
		if rr := upgradePost(h, url.Values{"item": {"solo_plus"}}, site, cookie); rr.Code != http.StatusForbidden {
			t.Fatalf("%s post: %d", site, rr.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "http://app.kiff.dev/upgrade/buy", strings.NewReader("item=solo_plus"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden || len(api.asked()) != 0 {
		t.Fatalf("cross-origin post: %d, checkouts %v", rr.Code, api.asked())
	}

	rr = upgradePost(h, url.Values{"item": {"solo_plus"}, "lang": {"de"}, "from": {"windows"}}, "same-origin", cookie)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "https://checkout.stripe.com/c/pay/cs_test_upgrade" {
		t.Fatalf("buy: %d %q", rr.Code, rr.Header().Get("Location"))
	}
	if got := api.asked(); len(got) != 1 || got[0]["plan"] != "solo_plus" || got[0]["pack"] != "" {
		t.Fatalf("checkout asked %v", got)
	}
	if rr.Header().Get("Cache-Control") != "no-store" || rr.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("buy headers: %v", rr.Header())
	}
	var mark *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "kiff_upgrade" {
			mark = c
		}
	}
	if mark == nil || !mark.HttpOnly || mark.Path != "/upgrade" {
		t.Fatalf("no mark cookie: %v", rr.Result().Cookies())
	}

	// Back from Stripe (the address KIFF gave it): in the language and with
	// the app the person left with.
	body := upgradeGet(h, "/upgrade?paid=plan", cookie, mark).Body.String()
	de := words.UpgradeIn("de")
	if !strings.Contains(body, `href="tafs://upgrade/done"`) || !strings.Contains(body, `<html lang="de"`) ||
		!strings.Contains(body, "<h1>"+html.EscapeString(de.Confirming)+"</h1>") || strings.Contains(body, html.EscapeString(de.PaidTitle("Solo Plus"))) {
		t.Errorf("paid page after buying in German from Windows, before KIFF shows the plan:\n%s", body)
	}

	// A pack the offering doesn't list, a plan it doesn't sell here, or a
	// made-up id: no checkout, back to the page.
	for _, item := range []string{"credits-500", "company", "gold", "", "https://evil.example"} {
		rr := upgradePost(h, url.Values{"item": {item}}, "same-origin", cookie)
		if rr.Code != http.StatusSeeOther || !strings.HasPrefix(rr.Header().Get("Location"), "/upgrade") {
			t.Errorf("item %q: %d %q", item, rr.Code, rr.Header().Get("Location"))
		}
	}
	if got := api.asked(); len(got) != 1 {
		t.Fatalf("checkouts for items not on sale: %v", got[1:])
	}

	// A pack, where the offering sells packs.
	api.mu.Lock()
	api.offering = "kiff-offering-web.json"
	api.mu.Unlock()
	rr = upgradePost(h, url.Values{"item": {"credits-1500"}}, "same-origin", cookie)
	if got := api.asked(); rr.Code != http.StatusSeeOther || len(got) != 2 || got[1]["pack"] != "credits-1500" || got[1]["plan"] != "" {
		t.Fatalf("pack: %d %v", rr.Code, got)
	}
	// The current plan isn't sold again.
	if rr := upgradePost(h, url.Values{"item": {"solo"}}, "same-origin", cookie); rr.Code != http.StatusSeeOther || len(api.asked()) != 2 {
		t.Fatalf("current plan: %d %v", rr.Code, api.asked())
	}
	// A GET of the Buy address never buys.
	if rr := upgradeGet(h, "/upgrade/buy?item=solo_plus", cookie); rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade" || len(api.asked()) != 2 {
		t.Fatalf("GET buy: %d %q", rr.Code, rr.Header().Get("Location"))
	}
}

// Someone who isn't the billing manager can't buy by posting either: the
// API refuses, and the page is shown again.
func TestUpgradeBuyRefusedGoesBack(t *testing.T) {
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/offering":
			b, _ := os.ReadFile(filepath.Join("testdata", "offering", "kiff-offering-web-no-plan.json"))
			var c struct{ Answer json.RawMessage }
			_ = json.Unmarshal(b, &c)
			_, _ = w.Write(c.Answer)
		case "/v1/me/memberships":
			writeJSONForTest(w, 200, map[string]any{"memberships": []map[string]string{{"tenant_id": "t_1", "role": "viewer", "status": "active"}}})
		case "/v1/me/billing/checkout":
			writeJSONForTest(w, 403, map[string]string{"error": "choosing the plan is the account's billing admin's"})
		}
	}))
	defer refusing.Close()
	client, _ := apiclient.NewSessionAwareWithTransport(refusing.URL, 0, refusing.Client().Transport)
	mgr := newTestSessionManager(t)
	mux := http.NewServeMux()
	handlers.NewUpgradeHandler(client, mgr, handlers.StaticBearerSource(), nil).Register(mux)
	h := handlers.RequireSession(mgr)(handlers.NewAccountsHandler(client, mgr, handlers.StaticBearerSource(), nil).SelectTenant(mux))
	signed := httptest.NewRecorder()
	_ = mgr.Issue(signed, session.Session{Subject: "viewer", Bearer: "b", Tenant: "t_1", ExpiresAt: time.Now().Add(time.Hour)})
	rr := upgradePost(h, url.Values{"item": {"solo"}, "lang": {"fr"}}, "same-origin", signed.Result().Cookies()[0])
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?lang=fr&plan=solo" {
		t.Fatalf("refused: %d %q", rr.Code, rr.Header().Get("Location"))
	}
}

// The page and its Buy are one person's: never stored by a cache, never
// sending a Referer, never framed.
func TestUpgradeHeaders(t *testing.T) {
	h, _, cookie := upgradeServer(t, &upgradeAPI{offering: "kiff-offering-web.json", caps: managerCaps})
	for _, target := range []string{"/upgrade", "/upgrade?paid=pack", "/upgrade/buy"} {
		rr := upgradeGet(h, target, cookie)
		if rr.Header().Get("Cache-Control") != "no-store" || rr.Header().Get("Referrer-Policy") != "no-referrer" ||
			!strings.Contains(rr.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			!strings.HasSuffix(rr.Header().Get("Content-Security-Policy"), "; form-action 'self' https://checkout.stripe.com https://invoice.stripe.com") {
			t.Errorf("%s: headers %v", target, rr.Header())
		}
	}
}

// The page speaks the language ?lang= names, or the browser's, in its own
// words around KIFF's; Arabic reads right to left.
func TestUpgradeSpeaksTheAppsLanguage(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	ja := words.UpgradeIn("ja")
	body := upgradeGet(h, "/upgrade?lang=ja", cookie).Body.String()
	for _, s := range []string{`<html lang="ja"`, ja.Heading, ja.YourPlan, ja.CurrentPlan, ja.CompanyTitle, ja.StripeLine, ja.Terms, "/legal/japan/ja"} {
		if !strings.Contains(body, s) {
			t.Errorf("ja: missing %q", s)
		}
	}
	if strings.Contains(body, words.UpgradeIn("en").Heading) {
		t.Error("ja: English heading")
	}
	req := httptest.NewRequest(http.MethodGet, "http://app.kiff.dev/upgrade", nil)
	req.Header.Set("Accept-Language", "de-AT,de;q=0.9,en;q=0.5")
	req.AddCookie(cookie)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if de := words.UpgradeIn("de"); !strings.Contains(rr.Body.String(), de.Heading) || !strings.Contains(rr.Body.String(), "/de/terms") {
		t.Error("Accept-Language de: not German")
	}
	body = upgradeGet(h, "/upgrade?lang=zh-Hant", cookie).Body.String()
	if !strings.Contains(body, `<html lang="zh-Hant"`) || !strings.Contains(body, words.UpgradeIn("zh").Heading) {
		t.Error("zh-Hant: not Traditional Chinese")
	}
	if body := upgradeGet(h, "/upgrade?lang=ar", cookie).Body.String(); !strings.Contains(body, `<html lang="ar" dir="rtl"`) {
		t.Error("ar: not right to left")
	}
	if got := api.langs; len(got) < 4 || got[0] != "ja" || got[1] != "de" || got[2] != "zh" {
		t.Errorf("offering asked in %v", got)
	}
}

// markFrom is the upgrade cookie a Buy set.
func markFrom(t *testing.T, rr *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == "kiff_upgrade" {
			return c
		}
	}
	t.Fatalf("no mark cookie: %d %v", rr.Code, rr.Result().Cookies())
	return nil
}

// The paid page says what KIFF shows, never what the Buy-time cookie or the
// address claims: a plan is "You're on" only once the fresh offering marks
// the plan this browser went to buy current; until then, and after a cancel
// or a typed ?paid=plan, it says only that a payment may be going through.
func TestUpgradePaidPlanOnlyWhenKIFFShowsIt(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	en := words.UpgradeIn("en")
	pending := html.EscapeString(en.Confirming)
	claims := func(body string) []string {
		var said []string
		for _, s := range []string{html.EscapeString(en.PaidTitle("Solo Plus")), html.EscapeString(en.PaidTitle("Solo")), "You&#39;re on", html.EscapeString(en.Receipt), html.EscapeString(en.PaidApp), "up-paid-tick"} {
			if strings.Contains(body, s) {
				said = append(said, s)
			}
		}
		return said
	}

	// Typed, with no Buy behind it: nothing to wait for, nothing claimed.
	body := upgradeGet(h, "/upgrade?paid=plan", cookie).Body.String()
	if !strings.Contains(body, pending) || len(claims(body)) != 0 {
		t.Errorf("typed paid=plan: pending %v, claims %v", strings.Contains(body, pending), claims(body))
	}

	// Bought Solo Plus, back before KIFF has it (or after a cancel, with
	// paid=plan typed): the offering doesn't show it current.
	mark := markFrom(t, upgradePost(h, url.Values{"item": {"solo_plus"}}, "same-origin", cookie))
	body = upgradeGet(h, "/upgrade?paid=plan", cookie, mark).Body.String()
	if !strings.Contains(body, pending) || len(claims(body)) != 0 {
		t.Errorf("before KIFF shows the plan: pending %v, claims %v", strings.Contains(body, pending), claims(body))
	}

	// The account is on another plan in KIFF: still not "You're on" either.
	api.mu.Lock()
	api.current = "solo"
	api.mu.Unlock()
	body = upgradeGet(h, "/upgrade?paid=plan", cookie, mark).Body.String()
	if !strings.Contains(body, pending) || len(claims(body)) != 0 {
		t.Errorf("on another plan: pending %v, claims %v", strings.Contains(body, pending), claims(body))
	}

	// KIFF has it: a plain reload says so.
	api.mu.Lock()
	api.current = "solo_plus"
	api.mu.Unlock()
	body = upgradeGet(h, "/upgrade?paid=plan", cookie, mark).Body.String()
	for _, s := range []string{en.PaidTitle("Solo Plus"), "3,000 credits a month", en.PaidApp, en.Receipt, en.BackToPlans} {
		if !strings.Contains(body, html.EscapeString(s)) {
			t.Errorf("once KIFF shows the plan: missing %q", s)
		}
	}
	if strings.Contains(body, pending) || strings.Contains(body, buyFor("solo_plus")) {
		t.Error("once KIFF shows the plan: still pending, or a Buy")
	}
}

// KIFF's API has no read of one pack's grant, so the paid page never says
// credits were added: it waits, neutrally.
func TestUpgradePaidPackNeverSaysAdded(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	en := words.UpgradeIn("en")
	mark := markFrom(t, upgradePost(h, url.Values{"item": {"credits-1500"}}, "same-origin", cookie))
	for _, cookies := range [][]*http.Cookie{{cookie, mark}, {cookie}} {
		body := upgradeGet(h, "/upgrade?paid=pack", cookies...).Body.String()
		if !strings.Contains(body, html.EscapeString(en.Confirming)) {
			t.Errorf("paid pack: no pending line")
		}
		for _, s := range []string{html.EscapeString(en.PackPaid(1500)), "credits added", html.EscapeString(en.Receipt), "up-paid-tick"} {
			if strings.Contains(body, s) {
				t.Errorf("paid pack: says %q", s)
			}
		}
	}
}

// The Buy sends the browser only to Stripe's checkout host: https, the host
// exactly, no port, no userinfo. Anything else the checkout answers goes
// back to the page, with no redirect, no mark, and the checkout-failed line.
func TestUpgradeBuyGoesOnlyToStripeCheckout(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	try := func(dest string) *httptest.ResponseRecorder {
		api.mu.Lock()
		api.checkout = dest
		api.mu.Unlock()
		return upgradePost(h, url.Values{"item": {"solo_plus"}}, "same-origin", cookie)
	}
	for _, dest := range []string{"https://checkout.stripe.com/c/pay/cs_test_a", "https://checkout.stripe.com/c/pay/cs_live_b#fid=x"} {
		if rr := try(dest); rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != dest {
			t.Errorf("%s: %d %q", dest, rr.Code, rr.Header().Get("Location"))
		} else {
			markFrom(t, rr)
		}
	}
	for _, dest := range []string{
		"https://evil.example/c/pay/cs_test_a",
		"https://checkout.stripe.com.evil.example/c/pay",
		"https://evil.example/checkout.stripe.com",
		"https://checkout.stripe.com:8443/c/pay/cs_test_a",
		"https://checkout.stripe.com:443/c/pay/cs_test_a",
		(&url.URL{Scheme: "https", User: url.User("x"), Host: "checkout.stripe.com", Path: "/c/pay/cs_test_a"}).String(),
		(&url.URL{Scheme: "https", User: url.UserPassword("x", "y"), Host: "checkout.stripe.com", Path: "/c/pay/cs_test_a"}).String(),
		"http://checkout.stripe.com/c/pay/cs_test_a",
		"//checkout.stripe.com/c/pay/cs_test_a",
		"/c/pay/cs_test_a",
		"https:checkout.stripe.com",
		"javascript:alert(1)",
		"stripe.com",
	} {
		rr := try(dest)
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?plan=solo_plus" {
			t.Errorf("%s: %d %q, want back to the page", dest, rr.Code, rr.Header().Get("Location"))
		}
		for _, c := range rr.Result().Cookies() {
			if c.Name == "kiff_upgrade" {
				t.Errorf("%s: marked as gone to pay", dest)
			}
		}
		// The page, again, says the checkout didn't open.
		body := upgradeGet(h, rr.Header().Get("Location"), append(rr.Result().Cookies(), cookie)...).Body.String()
		if !strings.Contains(body, html.EscapeString(words.UpgradeIn("en").CheckoutFailed)) {
			t.Errorf("%s: no checkout-failed line", dest)
		}
	}
}

// A Buy is for the account the page showed: the page posts it, and a Buy
// whose account isn't the request's selected one (switched to another in
// another tab, or the shown one's membership gone), or that names none,
// goes back to the page with no checkout, no mark and no call to KIFF.
func TestUpgradeBuyIsForTheAccountShown(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web-no-plan.json", caps: managerCaps}
	h, mgr, cookie := upgradeServer(t, api)
	body := upgradeGet(h, "/upgrade?lang=de&from=windows", cookie).Body.String()
	if !strings.Contains(body, `<input type="hidden" name="tenant" value="t_1">`) || !strings.Contains(body, `action="/upgrade/buy?from=windows&amp;lang=de"`) {
		t.Fatalf("the Buy doesn't post the account shown:\n%s", body)
	}
	if !strings.Contains(body, html.EscapeString("Ana's tafs")) {
		t.Fatal("the page doesn't name the account")
	}

	refused := func(name string, form url.Values, cookies ...*http.Cookie) {
		t.Helper()
		n := len(api.called(0))
		rr := upgradePostTo(h, "/upgrade/buy", form, "same-origin", cookies...)
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?from=windows&lang=de" {
			t.Errorf("%s: %d %q, want back to the page", name, rr.Code, rr.Header().Get("Location"))
		}
		for _, c := range rr.Result().Cookies() {
			if c.Name == "kiff_upgrade" {
				t.Errorf("%s: marked as gone to pay", name)
			}
		}
		if calls := api.called(n); len(calls) != 0 {
			t.Errorf("%s: asked KIFF %v", name, calls)
		}
	}
	buy := func(tenant ...string) url.Values {
		f := url.Values{"item": {"solo_plus"}, "lang": {"de"}, "from": {"windows"}}
		if len(tenant) > 0 {
			f["tenant"] = tenant
		}
		return f
	}
	// Switched to t_2 in another tab, then the Buy pressed on t_1's page.
	refused("switched account", buy("t_1"), upgradeSession(t, mgr, "t_2"))
	// t_1's membership ended: the request selects t_2.
	api.mu.Lock()
	api.accounts = []string{"t_2"}
	api.mu.Unlock()
	refused("membership gone", buy("t_1"), cookie)
	api.mu.Lock()
	api.accounts = nil
	api.mu.Unlock()
	refused("another account", buy("t_2"), cookie)
	refused("no account", buy(), cookie)
	refused("an empty account", buy(""), cookie)
	refused("a blank account", buy("  "), cookie)
	if got := api.asked(); len(got) != 0 {
		t.Fatalf("checkouts: %v", got)
	}

	// The account shown, still selected: the checkout, for it, marked as
	// /upgrade's so Stripe comes back here.
	rr := upgradePostTo(h, "/upgrade/buy", buy("t_1"), "same-origin", cookie)
	if rr.Code != http.StatusSeeOther || !strings.HasPrefix(rr.Header().Get("Location"), "https://checkout.stripe.com/") {
		t.Fatalf("buy: %d %q", rr.Code, rr.Header().Get("Location"))
	}
	markFrom(t, rr)
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.checkouts) != 1 || api.tenants[0] != "t_1" ||
		fmt.Sprint(api.checkouts[0]) != fmt.Sprint(map[string]string{"plan": "solo_plus", "from": "upgrade"}) {
		t.Fatalf("checkout: %v for %v", api.checkouts, api.tenants)
	}
}

// /upgrade's pack checkout carries /upgrade's flag, and nothing else: no
// request answered, no address.
func TestUpgradeBuyPackSaysItIsUpgrades(t *testing.T) {
	api := &upgradeAPI{offering: "kiff-offering-web.json", caps: managerCaps}
	h, _, cookie := upgradeServer(t, api)
	if rr := upgradePost(h, url.Values{"item": {"credits-1500"}}, "same-origin", cookie); rr.Code != http.StatusSeeOther {
		t.Fatalf("pack: %d", rr.Code)
	}
	if got := api.asked(); len(got) != 1 || fmt.Sprint(got[0]) != fmt.Sprint(map[string]string{"pack": "credits-1500", "from": "upgrade"}) {
		t.Fatalf("pack checkout: %v", got)
	}
}
