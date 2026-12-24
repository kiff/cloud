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

	"github.com/kiff/cloud/api/internal/testdb"
)

// The Card is the ceiling in every mode. A relay's pay over its Card's own
// per-purchase limit (a €12.00 checkout on a Card of €10.00 a purchase) goes
// gateway → planque's describe → the API's permit gate and decision on this
// code, and is refused there, asked each time or within limits alike: its case
// ends refused, nothing is held for an approval that couldn't let it through,
// and only the describe reaches the tool.
func TestAPayOverItsCardIsRefusedInEveryMode(t *testing.T) {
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
	for _, mode := range []string{"ask_each_time", "within_limits"} {
		t.Run(mode, func(t *testing.T) {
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
				"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
			gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
			start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
				"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
			rule := map[string]any{"mode": mode, "currency": "EUR", "per_purchase": 1000, "purchases_per_day": 10,
				"deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"shop_system", "card_on_page"}}
			if mode == "within_limits" {
				rule["per_day"] = 20000
			}
			card := map[string]any{"id": "card-e2e-over", "subject": "agt_e2e", "domain": "gateway",
				"grants":     []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}},
				"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
			issue := issueCard
			if mode == "within_limits" {
				issue = func(t *testing.T, api, owner, tenantID string, card any) (int, map[string]any) {
					return issueBuyingAlone(t, pool, api, owner, tenantID, card)
				}
			}
			if code, out := issue(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
				t.Fatalf("issue the Card: %d %v", code, out)
			}
			code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "pay_relay", "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": "c7", "kiff_operation_id": "op-over"}}})
			res, _ := out["result"].(map[string]any)
			if code != http.StatusOK || res == nil {
				t.Fatalf("the pay: %d %v", code, out)
			}
			var texts []string
			for _, c := range res["content"].([]any) {
				texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
			}
			text := strings.Join(texts, " | ")
			if isErr, _ := res["isError"].(bool); !isErr || !strings.Contains(text, "purchase_over_card") || !strings.Contains(text, "over the Card's per-purchase limit") {
				t.Fatalf("a pay over its Card: %s", text)
			}
			resp, err := http.Get("http://" + relay + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var calls struct{ Calls int }
			_ = json.NewDecoder(resp.Body).Decode(&calls)
			if calls.Calls != 1 {
				t.Fatalf("the tool received %d calls, want the describe only", calls.Calls)
			}
			var n int
			var state string
			if err := pool.QueryRow(ctx, `SELECT count(DISTINCT case_id), coalesce(max(state), '') FROM purchase.cases WHERE tenant_id = $1`, tenantID).Scan(&n, &state); err != nil {
				t.Fatal(err)
			}
			if n != 1 || state != "refused" {
				t.Fatalf("the case: %d, %q", n, state)
			}
			var held int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1`, tenantID).Scan(&held); err != nil {
				t.Fatal(err)
			}
			if held != 0 {
				t.Fatalf("%d holds for a purchase no approval could let through", held)
			}
		})
	}
}
