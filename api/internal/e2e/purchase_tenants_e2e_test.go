package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/testdb"
)

// In the test phase, purchases are on only for the accounts KIFF_PURCHASES_TENANTS names. The same relay pay that
// opens its case for a listed account (TestAPayOpensItsCaseFromPlanquesSignedCheckout) is, for an account the list
// doesn't name, or with no account named at all, refused before it's decided (purchases_off): never held for the
// owner with an amount nobody read, no case opened, and nothing sent to the tool, not even planque's describe.
// Through the gateway, on this code.
func TestAPayFromAnAccountPurchasesArentOnForIsRefused(t *testing.T) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	ctx := context.Background()
	root, _ := filepath.Abs("../../..")
	bins := t.TempDir()
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api", "-tags", "e2e")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")

	for name, list := range map[string]string{
		"another account listed": "t_another_test_account",
		"no account listed":      "",
	} {
		t.Run(name, func(t *testing.T) {
			pool, tenantID := newTenant(t, ctx, dbURL)
			owner := "e2e-owner-" + strings.ToLower(tenantID)
			k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			priv, _ := x509.MarshalPKCS8PrivateKey(k)
			pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)

			relay := freeAddr(t)
			start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID)
			relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"

			apiAddr, gwAddr := freeAddr(t), freeAddr(t)
			start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
				"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
				"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + list, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test",
				"KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
			gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
			start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
				"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
				"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + list}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
			api, gw := "http://"+apiAddr, "http://"+gwAddr

			key := func(body map[string]any) string {
				code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
				if code != http.StatusCreated && code != http.StatusOK {
					t.Fatalf("mint key %v: %d %v", body, code, out)
				}
				return out["plaintext"].(string)
			}
			connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
			agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_e2e", "roles": []string{"gateway_agent"}})
			if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "pay_relay", "url": relayURL, "tool": "browse_pay",
				"mode": "verify", "audience": relayURL, "idempotency_argument": "planque_op", "app": "e2e"}); code != http.StatusCreated {
				t.Fatalf("connect the relay's pay: %d %v", code, out)
			}
			card := map[string]any{"id": "card-e2e-pay", "subject": "agt_e2e", "domain": "gateway",
				"grants": []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": map[string]any{"mode": "within_limits", "currency": "EUR",
					"per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 3, "purchases_per_day": 10, "deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"shop_system", "card_on_page"}}}},
				"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
			if code, out := issueBuyingAlone(t, pool, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
				t.Fatalf("issue the Card: %d %v", code, out)
			}

			code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "pay_relay", "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": "c7", "kiff_operation_id": "op-pay-1"}}})
			res, _ := out["result"].(map[string]any)
			if code != http.StatusOK || res == nil {
				t.Fatalf("the pay: %d %v", code, out)
			}
			var texts []string
			for _, c := range res["content"].([]any) {
				texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
			}
			text := strings.Join(texts, " | ")
			if isErr, _ := res["isError"].(bool); !isErr || !strings.Contains(text, "Not sent: purchases aren't on for this account") || strings.Contains(text, "HELD") {
				t.Fatalf("the pay of an account purchases aren't on for: %v %s", isErr, text)
			}

			resp, err := http.Get("http://" + relay + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			var got struct{ Calls int }
			_ = json.NewDecoder(resp.Body).Decode(&got)
			resp.Body.Close()
			if got.Calls != 0 {
				t.Fatalf("the tool received %d calls, want none: no describe for an account purchases aren't on for", got.Calls)
			}
			// With purchases off the API never applies the purchase schema, so a fresh database may not have it yet: apply
			// it here, so the count reads no case rather than no table, whatever ran before.
			if err := purchase.ApplySchema(ctx, pool); err != nil {
				t.Fatal(err)
			}
			var cases int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM purchase.cases WHERE tenant_id = $1`, tenantID).Scan(&cases); err != nil {
				t.Fatal(err)
			}
			if cases != 0 {
				t.Fatalf("a case was opened: %d", cases)
			}
		})
	}
}
