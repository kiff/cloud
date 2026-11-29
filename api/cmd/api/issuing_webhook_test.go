package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/purchase"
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
	for _, line := range []string{"purchase schema: applied", "phase=test", "connected_accounts=1", "were skipped"} {
		if !strings.Contains(out, line) {
			t.Errorf("the log has no %q:\n%s", line, out)
		}
	}
	if strings.Contains(out, "acct_1") || strings.Contains(out, "t_test_one") || strings.Contains(out, "t_real") {
		t.Errorf("the log names an id:\n%s", out)
	}
	env[envPurchasesLive] = "on"
	if live, _ := purchaseStore(ctx, pool, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil))); !live.Live {
		t.Fatal("KIFF_PURCHASES_LIVE=on isn't the live phase")
	}
}
