package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kiff/kiff/pkg/kiff/actor"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/purchase"
	cloudruntime "github.com/kiff/cloud/api/internal/runtime"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// The issuer's webhook is served only with both endpoints' secrets: half configured, it isn't served and says which is
// missing, so purchases never run with authorizations answered and nothing ever settled; with neither, it's off.
func TestTheIssuingWebhookNeedsBothSecrets(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	store := &purchase.Store{}
	for name, c := range map[string]struct {
		vars  map[string]string
		serve bool
		why   string
	}{
		"neither":          {map[string]string{}, false, ""},
		"the live alone":   {map[string]string{envIssuingWebhookSecret: "whsec_test_live"}, false, envIssuingEventsSecret + " is unset"},
		"the events alone": {map[string]string{envIssuingEventsSecret: "whsec_test_events"}, false, envIssuingWebhookSecret + " is unset"},
		"a blank events":   {map[string]string{envIssuingWebhookSecret: "whsec_test_live", envIssuingEventsSecret: "  "}, false, envIssuingEventsSecret + " is unset"},
		"both":             {map[string]string{envIssuingWebhookSecret: "whsec_test_live", envIssuingEventsSecret: "whsec_test_events", envStripeAPIVersion: "2026-11-18.endive"}, true, ""},
	} {
		hook, why := issuingWebhook(store, nil, env(c.vars))
		if (hook != nil) != c.serve || !strings.HasPrefix(why, c.why) || (c.why == "" && why != "") {
			t.Errorf("%s: served %v, why %q", name, hook != nil, why)
		}
		if hook != nil && (hook.Secret != "whsec_test_live" || hook.EventsSecret != "whsec_test_events" || hook.StripeVersion != "2026-11-18.endive") {
			t.Errorf("%s: %+v", name, hook)
		}
	}
}

// The purchases' store as configured: the test phase unless KIFF_PURCHASES_LIVE=on, the listed accounts only, and
// each listed account's connected account recorded at start; one for an account not listed, or not tenant=acct_…, is
// skipped, never recorded.
func TestThePurchaseStoreIsConfiguredForItsTestAccountsOnly(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := purchase.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE purchase.accounts`); err != nil {
		t.Fatal(err)
	}
	// An account recorded at an earlier start, since dropped from the configuration.
	if _, err := pool.Exec(ctx, `INSERT INTO purchase.accounts (tenant_id, account) VALUES ('t_dropped', 'acct_1Dropped')`); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logged, nil))
	env := map[string]string{
		envPurchaseTenants:  "t_test_one",
		envPurchaseAccounts: "t_test_one=acct_1TestOne, t_real=acct_1Real, junk",
	}
	store, tenants := purchaseStore(ctx, pool, func(k string) string { return env[k] }, logger)
	if store.Live || !tenants.Allows("t_test_one") || tenants.Allows("t_real") {
		t.Fatalf("live %v, tenants %v", store.Live, tenants)
	}
	rows, err := pool.Query(ctx, `SELECT tenant_id, account FROM purchase.accounts ORDER BY tenant_id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var tn, acct string
		_ = rows.Scan(&tn, &acct)
		got = append(got, tn+"="+acct)
	}
	rows.Close()
	if len(got) != 1 || got[0] != "t_test_one=acct_1TestOne" {
		t.Fatalf("recorded accounts: %v", got)
	}
	out := logged.String()
	for _, line := range []string{"purchase schema: applied", "phase=test", "connected_accounts=1", "were skipped", "no longer configured were removed"} {
		if !strings.Contains(out, line) {
			t.Errorf("the log has no %q:\n%s", line, out)
		}
	}
	if strings.Contains(out, "acct_1") || strings.Contains(out, "t_test_one") || strings.Contains(out, "t_real") || strings.Contains(out, "t_dropped") {
		t.Errorf("the log names an id:\n%s", out)
	}
	env[envPurchasesLive] = "on"
	if live, _ := purchaseStore(ctx, pool, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil))); !live.Live {
		t.Fatal("KIFF_PURCHASES_LIVE=on isn't the live phase")
	}
}

// Purchases are on only with KIFF_PURCHASES=on, and in the test phase only for the accounts named: set on with none
// named, they're off for every account, and the API says why, whatever started it (deploy.sh refuses that setup, but a
// hand-edited env file or a blanked secret doesn't pass through it). Only the live phase reads an empty list as every
// account.
func TestATestPhaseThatNamesNoAccountHasNoPurchases(t *testing.T) {
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	for name, c := range map[string]struct {
		vars map[string]string
		on   bool
		off  string
	}{
		"off":                         {map[string]string{}, false, ""},
		"test phase, none named":      {map[string]string{envPurchases: "on"}, false, purchase.NoTestAccount},
		"test phase, a blank list":    {map[string]string{envPurchases: "on", envPurchaseTenants: " , "}, false, purchase.NoTestAccount},
		"test phase, one named":       {map[string]string{envPurchases: "on", envPurchaseTenants: "t_test"}, true, ""},
		"live phase, none named":      {map[string]string{envPurchases: "on", envPurchasesLive: "on"}, false, purchase.NoLiveAccount},
		"live phase, all":             {map[string]string{envPurchases: "on", envPurchasesLive: "on", envPurchaseTenants: "all"}, true, ""},
		"test phase, all":             {map[string]string{envPurchases: "on", envPurchaseTenants: "all"}, false, purchase.NoAllInTest},
		"a list without purchases on": {map[string]string{envPurchaseTenants: "t_test"}, false, ""},
	} {
		if on, off := purchasesOn(env(c.vars)); on != c.on || off != c.off {
			t.Errorf("%s: on %v, off %q", name, on, off)
		}
	}
}

// Card fill is on only with KIFF_PURCHASE_CARD_FILL=test while purchases run in the test phase. In the live phase it's
// refused, whatever the variable says, and an ERROR says why: a card number reaches a worker's browser only for a test
// card.
func TestCardFillIsForTheTestPhaseOnly(t *testing.T) {
	for name, c := range map[string]struct {
		live  bool
		vars  map[string]string
		on    bool
		error bool
	}{
		"test phase, unset":         {false, map[string]string{}, false, false},
		"test phase, test":          {false, map[string]string{envPurchaseCardFill: "test"}, true, false},
		"test phase, another value": {false, map[string]string{envPurchaseCardFill: "on"}, false, false},
		"live phase, unset":         {true, map[string]string{}, false, false},
		"live phase, test":          {true, map[string]string{envPurchaseCardFill: "test"}, false, true},
	} {
		var log bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&log, nil))
		if on := cardFill(c.live, func(k string) string { return c.vars[k] }, logger); on != c.on {
			t.Errorf("%s: card fill %v", name, on)
		}
		if got := strings.Contains(log.String(), "level=ERROR") && strings.Contains(log.String(), "card fill was refused"); got != c.error {
			t.Errorf("%s: an ERROR %v:\n%s", name, got, log.String())
		}
	}
}

// Through the router, in the test phase: with no account named, neither the issuer's webhook nor any purchase route is
// served for any account, and an ERROR says why; with one named, the webhook is served, and that account's purchase
// routes answer while another account's don't.
func TestARouterInATestPhaseThatNamesNoAccountServesNoPurchase(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := purchase.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	resolver := auth.NewMapResolver()
	resolver.Set("owner-test", actor.Actor{ID: "actor-owner-test", Type: actor.TypeHuman, DisplayName: "owner-test", Roles: []string{"admin"}}, "t_test")
	resolver.Set("owner-real", actor.Actor{ID: "actor-owner-real", Type: actor.TypeHuman, DisplayName: "owner-real", Roles: []string{"admin"}}, "t_real")
	t.Setenv(envPurchases, "on")
	t.Setenv(envPurchasesLive, "")
	t.Setenv(envIssuingWebhookSecret, "whsec_test_one")
	t.Setenv(envIssuingEventsSecret, "whsec_test_two")
	router := func(tenants string) (http.Handler, *bytes.Buffer) {
		t.Setenv(envPurchaseTenants, tenants)
		var logged bytes.Buffer
		store := tenant.NewMemoryStore()
		return newRouter(routerDeps{
			provider:         auth.NewStubProvider(resolver),
			apiKeyStore:      auth.NewMemoryAPIKeyStore(),
			walletNonceStore: auth.NewMemoryWalletNonceStore(),
			walletStore:      auth.NewMemoryWalletStore(),
			resolver:         resolver,
			tenantRuntime:    cloudruntime.New(cloudruntime.NewMemoryResolver(store, domain.NewMemorySource(), executors.DefaultRegistry())),
			pool:             pool,
			purchaseSchema:   true,
			logger:           slog.New(slog.NewTextHandler(&logged, nil)),
		}), &logged
	}
	do := func(h http.Handler, method, path, bearer string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr.Code
	}

	none, logged := router("")
	if code := do(none, http.MethodPost, "/v1/issuing/authorizations", ""); code == http.StatusBadRequest {
		t.Fatalf("no account named: the issuer's webhook is served (%d)", code)
	}
	for _, who := range []string{"owner-test", "owner-real"} {
		if code := do(none, http.MethodGet, "/v1/me/purchase-merchants", who); code != http.StatusNotFound {
			t.Fatalf("no account named: %s's merchant asks answer %d", who, code)
		}
	}
	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), purchase.NoTestAccount) {
		t.Fatalf("no ERROR says why purchases are off:\n%s", logged.String())
	}

	one, _ := router("t_test")
	if code := do(one, http.MethodPost, "/v1/issuing/authorizations", ""); code != http.StatusBadRequest {
		t.Fatalf("one account named: the unsigned webhook answers %d, not the webhook's own 400", code)
	}
	if code := do(one, http.MethodGet, "/v1/me/purchase-merchants", "owner-test"); code == http.StatusNotFound {
		t.Fatal("one account named: its merchant asks aren't served")
	}
	if code := do(one, http.MethodGet, "/v1/me/purchase-merchants", "owner-real"); code != http.StatusNotFound {
		t.Fatalf("one account named: another account's merchant asks answer %d", code)
	}
}

// The platform's own Issuing (KIFF_PURCHASE_ACCOUNTS "tenant=platform") is for a listed test tenant in the test phase
// only: there it's recorded and counted in the start log (platform_accounts=1); in the live phase it's refused with an
// ERROR, never recorded, and a stale one is removed.
func TestThePlatformAccountIsForTheTestPhaseOnly(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := purchase.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE purchase.accounts`); err != nil {
		t.Fatal(err)
	}
	recorded := func() string {
		var account string
		_ = pool.QueryRow(ctx, `SELECT account FROM purchase.accounts WHERE tenant_id = 't_test_one'`).Scan(&account)
		return account
	}
	env := map[string]string{envPurchaseTenants: "t_test_one", envPurchaseAccounts: "t_test_one=platform"}

	var logged bytes.Buffer
	purchaseStore(ctx, pool, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(&logged, nil)))
	if recorded() != purchase.PlatformAccount || !strings.Contains(logged.String(), "platform_accounts=1") || strings.Contains(logged.String(), "level=ERROR") {
		t.Fatalf("the test phase: recorded %q\n%s", recorded(), logged.String())
	}

	env[envPurchasesLive] = "on"
	logged.Reset()
	purchaseStore(ctx, pool, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(&logged, nil)))
	if recorded() != "" || !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "platform_accounts=0") {
		t.Fatalf("the live phase: recorded %q\n%s", recorded(), logged.String())
	}
}
