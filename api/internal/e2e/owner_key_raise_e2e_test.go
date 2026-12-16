package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Stripe's read tool pinned to GetInvoices answers with each invoice's hosted
// page, a no-sign-in link (its pinned twin, STRIPE_LIST_INVOICES, hands out a
// link). Through the gateway, permitGate and decide, on a Card that opens
// irreversible and counts 50 calls a day:
//
//	(a) through the relay (permit mode), under the app stripe, it's held for
//	    its owner on every call and never reaches the tool;
//	(b) registered by the owner's own key straight to Stripe's server, with
//	    no app, it's held on every call the same way, and nothing is sent, so
//	    Stripe's server is never called;
//	(c) control: the same tool on any other server keeps no app's rows and
//	    runs inside the Card's count, reaching its tool.
//
// Category: authority
// Attack: a tool registered with the owner's own key, off the relay, carries no app, so a pinned read that hands out
// links runs under a Card that counts it instead of asking every call
func TestAnOwnerKeyPinnedReadThatHandsOutIsHeldOnEveryCall(t *testing.T) {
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
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")

	pool, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"stripe_api_read","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"parameters":{"type":"object"},"idempotency_key":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", tools)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", tools)
	relayURL := "http://" + relay + "/v1/relay"

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL,
		universal, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text",
		// Nothing leaves this machine: a call to Stripe's server that wasn't held goes to a closed port, never to Stripe.
		"HTTPS_PROXY=http://127.0.0.1:9", "https_proxy=http://127.0.0.1:9", "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost"},
		"http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agent := key(map[string]any{"label": "agent", "agent_id": "agt_inv", "roles": []string{"gateway_agent"}})

	invoices := json.RawMessage(`{"stripe_api_operation_id":"GetInvoices"}`)
	relayBody := map[string]any{"name": "invoices_relay", "url": relayURL, "tool": "stripe_api_read", "vendor_tool": "stripe_api_read", "mode": "verify",
		"audience": relayURL, "idempotency_argument": "idempotency_key", "app": "stripe", "read_only": true, "fixed_arguments": invoices}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, relayBody); code != http.StatusCreated {
		t.Fatalf("connect the relay's tool: %d %v", code, out)
	}
	for _, name := range []string{"invoices_stripe", "invoices_elsewhere"} {
		body := map[string]any{"name": name, "url": "http://" + direct + "/", "tool": "stripe_api_read", "read_only": true, "fixed_arguments": invoices}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	// Registering lists the server's tools, so the owner's connection is made on the test tool and then moved to
	// Stripe's own server in the store, as a registration there would keep it (spelled with the default port
	// and the root's dot, which registration accepts and which reach the same server). Its calls are held, so no test
	// call reaches Stripe.
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET upstream_url = 'https://mcp.stripe.com.:443/' WHERE tenant_id = $1 AND name = 'invoices_stripe'`, tenantID); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("move the owner's connection to Stripe's server: %v %v", tag, err)
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-inv-count", "subject": "agt_inv", "domain": "gateway",
		"grants": []map[string]any{{"action": "invoices_relay", "opens": irreversible}, {"action": "invoices_stripe", "opens": irreversible},
			{"action": "invoices_elsewhere", "opens": irreversible}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	n := 0
	try := func(tool string) (map[string]any, string) {
		t.Helper()
		n++
		args := map[string]any{"parameters": map[string]any{"limit": 3}}
		if tool == "invoices_relay" {
			args["idempotency_key"] = fmt.Sprintf("op-inv-%d", n)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw)
	}

	// (a) and (b): held on every call, the relay's and the owner's own, never sent.
	for _, tool := range []string{"invoices_relay", "invoices_stripe"} {
		for i := 0; i < 2; i++ {
			if kiff, raw := try(tool); kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "this read's answer holds a link or a key that opens without signing in, so it waits for approval each time") {
				t.Errorf("%s, call %d, on a Card that opens it and counts: not held with the each-call ask: %s", tool, i+1, raw)
			}
		}
	}
	if got := reachedAt(t, relay); got != 0 {
		t.Errorf("a held call reached the relay's tool: %d", got)
	}
	// (c) The control: the same pinned tool on another server has no app's rows to raise it, and runs within the count.
	if kiff, raw := try("invoices_elsewhere"); kiff["state"] == "held" || kiff["sent"] == "no" || reachedAt(t, direct) != 1 {
		t.Errorf("the same tool on another server: not sent within the Card's count: %s", raw)
	}
}
