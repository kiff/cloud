package handlers_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/words"
)

// The account is on Solo Plus, billed by Stripe, with tier_changes_web on:
// KIFF lists Solo as a downgrade and Solo Max as an upgrade, each with its
// note in the reader's language.
const changeOffering = `{"channel":"web","store":"web","billed_by":"stripe","words":{},"items":[
 {"id":"solo","kind":"plan","name":"Solo","product":"prod_s","buy":true,"change":"downgrade","line":"500 credits a month",
  "change_note":"You'll move to Solo at your next renewal, on 1 January 2027. Until then you keep your current credits."},
 {"id":"solo_plus","kind":"plan","name":"Solo Plus","product":"prod_p","current":true,"line":"3,000 credits a month"},
 {"id":"solo_max","kind":"plan","name":"Solo Max","product":"prod_m","buy":true,"change":"upgrade","line":"12,000 credits a month",
  "change_note":"Your new monthly credits start now."}]}`

// tierAPI is upgradeAPI with KIFF's tier routes: the preview it answers,
// and the change, recording each key, plan and account it was asked for.
type tierAPI struct {
	*upgradeAPI
	mu            sync.Mutex
	previewStatus int
	changeStatus  int
	changeBody    map[string]any
	previews      []string
	keys, plans   []string
	tenants       []string
}

func newTierAPI(offering string) *tierAPI {
	return &tierAPI{upgradeAPI: &upgradeAPI{caps: managerCaps, answer: []byte(offering)}, changeBody: map[string]any{"change": "now", "pending": false}}
}

func (a *tierAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/me/billing/tier" {
		a.upgradeAPI.ServeHTTP(w, r)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == http.MethodGet {
		plan := r.URL.Query().Get("plan")
		a.previews = append(a.previews, plan)
		if a.previewStatus != 0 {
			writeJSONForTest(w, a.previewStatus, map[string]string{"error": "change_pending"})
			return
		}
		if plan == "solo" {
			writeJSONForTest(w, 200, map[string]any{"change": "period_end", "plan": plan, "from": "2027-01-01T00:00:00Z", "credits": 500})
			return
		}
		writeJSONForTest(w, 200, map[string]any{"change": "now", "plan": plan, "credits": 12000,
			"charge": map[string]any{"amount": 9990, "currency": "eur", "text": "€99.90"}})
		return
	}
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	a.keys = append(a.keys, r.Header.Get("Idempotency-Key"))
	a.plans = append(a.plans, body["plan"])
	a.tenants = append(a.tenants, r.Header.Get(apiclient.TenantHeader))
	status := a.changeStatus
	if status == 0 {
		status = 200
	}
	writeJSONForTest(w, status, a.changeBody)
}

func (a *tierAPI) changes() (keys, plans, tenants []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.keys...), append([]string(nil), a.plans...), append([]string(nil), a.tenants...)
}

var sheetKey = regexp.MustCompile(`name="key" value="([0-9a-f]{32})"`)

// sheet opens the confirm sheet for plan and returns the page and its key.
func sheet(t *testing.T, h http.Handler, plan string, c *http.Cookie) (string, string) {
	t.Helper()
	rr := upgradeGet(h, "/upgrade/change?plan="+plan, c)
	if rr.Code != http.StatusOK {
		t.Fatalf("sheet %s: %d %s", plan, rr.Code, rr.Header().Get("Location"))
	}
	page := html.UnescapeString(rr.Body.String())
	m := sheetKey.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("sheet %s has no key:\n%s", plan, page)
	}
	return page, m[1]
}

func confirm(h http.Handler, plan, key string, c *http.Cookie) *httptest.ResponseRecorder {
	return upgradePostTo(h, "/upgrade/change", url.Values{"plan": {plan}, "key": {key}, "tenant": {"t_1"}}, "same-origin", c)
}

// landing reads the page a redirect lands on, with the cookies it set.
func landing(h http.Handler, rr *httptest.ResponseRecorder, c *http.Cookie) string {
	cookies := append([]*http.Cookie{c}, rr.Result().Cookies()...)
	return html.UnescapeString(upgradeGet(h, rr.Header().Get("Location"), cookies...).Body.String())
}

func TestUpgradeTierChangeOffersTheSheetNotACheckout(t *testing.T) {
	api := newTierAPI(changeOffering)
	h, _, c := upgradeServer(t, api)
	page := html.UnescapeString(upgradeGet(h, "/upgrade", c).Body.String())
	for _, plan := range []string{"solo", "solo_max"} {
		if !strings.Contains(page, `href="/upgrade/change?plan=`+plan+`"`) {
			t.Errorf("no change link for %s", plan)
		}
		if strings.Contains(page, buyFor(plan)) {
			t.Errorf("%s has a checkout's Buy: a web checkout never changes a plan", plan)
		}
	}
	if strings.Contains(page, `plan=solo_plus"`) {
		t.Error("the current plan offers a change")
	}
}

func TestUpgradeTierChangeSheetSaysWhatItDoes(t *testing.T) {
	api := newTierAPI(changeOffering)
	h, _, c := upgradeServer(t, api)
	w := words.UpgradeIn("en")
	page, key := sheet(t, h, "solo_max", c)
	for _, want := range []string{w.Choose("Solo Max"), "Your new monthly credits start now.", w.ChangeCharge("€99.90"), w.ConfirmChange, `name="tenant" value="t_1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("upgrade sheet lacks %q", want)
		}
	}
	page, key2 := sheet(t, h, "solo", c)
	if !strings.Contains(page, "on 1 January 2027") || strings.Contains(page, "today, VAT included") {
		t.Errorf("downgrade sheet: %s", page)
	}
	if key == key2 {
		t.Error("two sheets share a key")
	}
	if keys, _, _ := api.changes(); len(keys) != 0 {
		t.Fatalf("a sheet changed the plan: %v", keys)
	}
}

func TestUpgradeTierChangeUpgradeGoesToThePaidPage(t *testing.T) {
	api := newTierAPI(changeOffering)
	h, _, c := upgradeServer(t, api)
	_, key := sheet(t, h, "solo_max", c)
	rr := confirm(h, "solo_max", key, c)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?paid=plan" {
		t.Fatalf("upgrade: %d %s", rr.Code, rr.Header().Get("Location"))
	}
	keys, plans, tenants := api.changes()
	if len(keys) != 1 || keys[0] != key || plans[0] != "solo_max" || tenants[0] != "t_1" {
		t.Fatalf("asked: %v %v %v", keys, plans, tenants)
	}
}

func TestUpgradeTierChangeGoesOnlyToStripesInvoice(t *testing.T) {
	for dest, want := range map[string]string{
		"https://invoice.stripe.com/i/acct_1/test_abc":  "https://invoice.stripe.com/i/acct_1/test_abc",
		"https://invoice.stripe.com.evil.test/i/x":      "/upgrade?paid=plan",
		"http://invoice.stripe.com/i/x":                 "/upgrade?paid=plan",
		"https://user@invoice.stripe.com/i/x":           "/upgrade?paid=plan",
		"https://checkout.stripe.com/c/pay/cs_test_abc": "/upgrade?paid=plan",
	} {
		api := newTierAPI(changeOffering)
		api.changeBody = map[string]any{"change": "now", "pending": true, "invoice_url": dest}
		h, _, c := upgradeServer(t, api)
		_, key := sheet(t, h, "solo_max", c)
		if got := confirm(h, "solo_max", key, c).Header().Get("Location"); got != want {
			t.Errorf("%s: went to %s, want %s", dest, got, want)
		}
	}
}

func TestUpgradeTierChangeDowngradeSaysWhen(t *testing.T) {
	api := newTierAPI(changeOffering)
	api.changeBody = map[string]any{"change": "period_end", "from": "2027-01-01T00:00:00Z"}
	h, _, c := upgradeServer(t, api)
	_, key := sheet(t, h, "solo", c)
	rr := confirm(h, "solo", key, c)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade" {
		t.Fatalf("downgrade: %d %s", rr.Code, rr.Header().Get("Location"))
	}
	page := landing(h, rr, c)
	if !strings.Contains(page, `role="status">You'll move to Solo at your next renewal, on 1 January 2027.`) {
		t.Fatalf("no notice:\n%s", page)
	}
	if strings.Contains(page, `class="up-flash"`) {
		t.Error("the notice is drawn as an error")
	}
}

func TestUpgradeTierChangeDeclinedAsksAgainWithANewKey(t *testing.T) {
	api := newTierAPI(changeOffering)
	api.changeStatus, api.changeBody = http.StatusPaymentRequired, map[string]any{"error": "payment_declined"}
	h, _, c := upgradeServer(t, api)
	_, key := sheet(t, h, "solo_max", c)
	rr := confirm(h, "solo_max", key, c)
	page := html.UnescapeString(rr.Body.String())
	if rr.Code != http.StatusOK || !strings.Contains(page, words.UpgradeIn("en").ChangeDeclined) {
		t.Fatalf("declined: %d %s", rr.Code, page)
	}
	// That key's answer is the decline: trying again needs another.
	if m := sheetKey.FindStringSubmatch(page); m == nil || m[1] == key {
		t.Fatalf("declined sheet's key: %v (was %s)", m, key)
	}
}

func TestUpgradeTierChangeFailedAsksAgainWithTheSameKey(t *testing.T) {
	api := newTierAPI(changeOffering)
	api.changeStatus, api.changeBody = http.StatusBadGateway, map[string]any{"error": "could not change the plan"}
	h, _, c := upgradeServer(t, api)
	_, key := sheet(t, h, "solo_max", c)
	rr := confirm(h, "solo_max", key, c)
	page := html.UnescapeString(rr.Body.String())
	if rr.Code != http.StatusOK || !strings.Contains(page, words.UpgradeIn("en").ChangeFailed) {
		t.Fatalf("failed: %d %s", rr.Code, page)
	}
	// Trying again sends the same key, so Stripe invoices at most once.
	if m := sheetKey.FindStringSubmatch(page); m == nil || m[1] != key {
		t.Fatalf("failed sheet's key: %v (was %s)", m, key)
	}
}

func TestUpgradeTierChangeWaiting(t *testing.T) {
	w := words.UpgradeIn("en")
	// Asked while another change waits: the sheet isn't drawn.
	api := newTierAPI(changeOffering)
	api.previewStatus = http.StatusConflict
	h, _, c := upgradeServer(t, api)
	rr := upgradeGet(h, "/upgrade/change?plan=solo_max", c)
	if rr.Code != http.StatusSeeOther || !strings.Contains(landing(h, rr, c), w.ChangeWaiting) {
		t.Fatalf("preview waiting: %d", rr.Code)
	}
	// Confirmed while another change began.
	api = newTierAPI(changeOffering)
	api.changeStatus, api.changeBody = http.StatusConflict, map[string]any{"error": "change_pending"}
	h, _, c = upgradeServer(t, api)
	_, key := sheet(t, h, "solo_max", c)
	rr = confirm(h, "solo_max", key, c)
	if rr.Code != http.StatusSeeOther || !strings.Contains(landing(h, rr, c), w.ChangeWaiting) {
		t.Fatalf("change waiting: %d", rr.Code)
	}
}

func TestUpgradeTierChangeAsksNothingItShouldnt(t *testing.T) {
	api := newTierAPI(changeOffering)
	h, mgr, c := upgradeServer(t, api)
	_, key := sheet(t, h, "solo_max", c)
	cases := map[string]*httptest.ResponseRecorder{
		"another account":      upgradePostTo(h, "/upgrade/change", url.Values{"plan": {"solo_max"}, "key": {key}, "tenant": {"t_2"}}, "same-origin", c),
		"no account":           upgradePostTo(h, "/upgrade/change", url.Values{"plan": {"solo_max"}, "key": {key}}, "same-origin", c),
		"no key":               confirm(h, "solo_max", "", c),
		"a key it didn't make": confirm(h, "solo_max", "not-a-key-of-this-page-0123456789", c),
		"the current plan":     confirm(h, "solo_plus", key, c),
		"a pack":               confirm(h, "credits-500", key, c),
		"another site":         upgradePostTo(h, "/upgrade/change", url.Values{"plan": {"solo_max"}, "key": {key}, "tenant": {"t_1"}}, "cross-site", c),
		"selected elsewhere":   confirm(h, "solo_max", key, upgradeSession(t, mgr, "t_2")),
	}
	for name, rr := range cases {
		if rr.Code == http.StatusOK {
			t.Errorf("%s: answered 200", name)
		}
	}
	if keys, _, _ := api.changes(); len(keys) != 0 {
		t.Fatalf("changed: %v", keys)
	}
	// Someone who doesn't manage billing gets no sheet, and asks no price.
	api = newTierAPI(changeOffering)
	api.caps = []string{"read"}
	h, _, c = upgradeServer(t, api)
	if rr := upgradeGet(h, "/upgrade/change?plan=solo_max", c); rr.Code != http.StatusSeeOther {
		t.Errorf("non-manager: %d", rr.Code)
	}
	if len(api.previews) != 0 {
		t.Errorf("non-manager priced: %v", api.previews)
	}
}

func TestUpgradeTierChangeNoneWhileKIFFNamesNone(t *testing.T) {
	// tier_changes_web off: KIFF names no change, and says to cancel first.
	api := newTierAPI(strings.NewReplacer(`"change":"downgrade",`, ``, `"change":"upgrade",`, ``).Replace(changeOffering))
	h, _, c := upgradeServer(t, api)
	if page := upgradeGet(h, "/upgrade", c).Body.String(); strings.Contains(page, "/upgrade/change") {
		t.Error("a change link with no change named")
	}
	rr := upgradeGet(h, "/upgrade/change?plan=solo_max", c)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/upgrade?plan=solo_max" {
		t.Fatalf("sheet with none named: %d %s", rr.Code, rr.Header().Get("Location"))
	}
	if len(api.previews) != 0 {
		t.Fatalf("priced: %v", api.previews)
	}
}
