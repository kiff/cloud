package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Under a Card that buys by itself, through gateway → permitGate → decide: what a purchase needs on the shop's pages reaches
// the page tool with nobody asked, and anything else there is held for its person and reaches nothing. The same clicks on a
// connection the Card doesn't pay by, and through a server that isn't a relay, are held too. Once the Card asks for each
// purchase, so does each click.
func TestTheClicksOfAPurchaseGoThroughTheGateway(t *testing.T) {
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

	tools := func(names ...string) string {
		f := filepath.Join(t.TempDir(), "tools.json")
		var list []string
		for _, name := range names {
			list = append(list, `{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"ref":{"type":"string"},"planque_op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}}`)
		}
		if err := os.WriteFile(f, []byte("["+strings.Join(list, ",")+"]"), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving its page tool and its pay behind its transport credential.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act", "browse_pay"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools("browse_act"))

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID,
		"KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_CARD_PAYS_TENANTS=" + tenantID, "KIFF_CARD_PAYS_DAY=EUR:25000:100000", noMail},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	// The agent is one of the account's, so its owner's run of it carries a grant KIFF signs, and the runtime's marks count.
	if code, out := call(t, http.MethodPost, api+"/v1/me/agents", owner, map[string]any{"id": "agt_shop"}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("add the agent: %d %v", code, out)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_shop", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	for name, tool := range map[string]string{"browse_act_k3x9": "browse_act", "browse_act_q1q1": "browse_act", "browse_pay_k3x9": "browse_pay"} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": relayURL, "tool": tool,
			"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "planque_op", "app": "browser"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_direct", "url": "http://" + other + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "planque_op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect a server that isn't a relay: %d %v", code, out)
	}
	open := []map[string]any{{"class": "irreversible"}}
	buys := map[string]any{"id": "card-buys", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{
		{"action": "browse_pay_k3x9", "opens": []map[string]any{{"class": "money"}}, "purchase": map[string]any{"mode": "within_limits", "currency": "EUR", "per_purchase": 3000, "per_day": 10000,
			"deliver_to": map[string]any{"name": "Test Buyer", "line1": "1 rue de l'Exemple", "postal_code": "75001", "city": "Paris", "country": "FR"},
			"categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"card_on_page"}}},
		{"action": "browse_act_k3x9", "opens": open}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}}
	if code, out := issueCard(t, api, owner, tenantID, buys); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that buys: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-asks", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "browse_act_q1q1", "opens": open}, {"action": "act_direct", "opens": open}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that asks: %d %v", code, out)
	}
	// Asked for once its Cards are in force: with none, KIFF gives no grant.
	granted, run := call(t, http.MethodPost, api+"/v1/me/run-grants", owner, map[string]any{"agent": "agt_shop"})
	runGrant, _ := run["grant"].(string)
	if granted != http.StatusOK || runGrant == "" {
		t.Fatalf("the owner's run grant: %d %v", granted, run)
	}
	reached := func() (n int64) {
		t.Helper()
		for _, addr := range []string{relay, other} {
			resp, err := http.Get("http://" + addr + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			var c struct{ Received, Calls int64 }
			_ = json.NewDecoder(resp.Body).Decode(&c)
			_ = resp.Body.Close()
			n += c.Received + c.Calls
		}
		return n
	}
	cart := map[string]any{"click": "c4", "label": "Add to cart", "submits": true, "form": map[string]any{"method": "post", "action": "https://shop.example/cart/add"}}
	typed := func(ref, value, label string, submits bool) map[string]any {
		return map[string]any{"fill": ref, "value": value, "label": label, "submits": submits}
	}
	try := func(name, tool, op string, goes bool, steps ...any) {
		t.Helper()
		before := reached()
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool,
			"arguments": map[string]any{"url": "https://shop.example/paper", "steps": steps, "planque_op": op}, "_meta": map[string]any{"dev.kiff/provenance": map[string]any{"w1": "request"}}}})
		req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+agentKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("KIFF-Run-Grant", runGrant)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		code := resp.StatusCode
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		of, _ := meta["dev.kiff/call"].(map[string]any)
		want, more, right := "held", int64(0), of["state"] == "held" && of["sent"] == "no"
		if goes {
			want, more, right = "sent", 1, of["state"] != "held" && of["state"] != "refused" && of["sent"] != "no"
		}
		if code != http.StatusOK || !right || reached() != before+more {
			raw, _ := json.Marshal(out)
			t.Errorf("%s: want %s, with %d calls more, had %d: %d %s", name, want, more, reached()-before, code, raw)
		}
	}
	try("two in the cart", "browse_act_k3x9", "op-cart", true, typed("f2", "2", "How many", false), cart)
	try("the address on the Card", "browse_act_k3x9", "op-address", true, typed("f5", "1 rue de l'Exemple", "Street", true), typed("f6", "75001", "Postal code", true))
	try("a newsletter", "browse_act_k3x9", "op-news", false, typed("f7", "a@b.example", "Your email", false), cart)
	try("a message to the shop", "browse_act_k3x9", "op-message", false, typed("f8", "Where is my order?", "Message", false), cart)
	// The job's own words, as the runtime marks them: a search by GET, and never what the next form sends.
	words := typed("w1", "Where is my order?", "Search", false)
	search := map[string]any{"press": "w1", "key": "Enter", "label": "Search", "submits": true, "form": map[string]any{"method": "get", "action": "https://shop.example/search"}}
	try("a search in the job's own words", "browse_act_k3x9", "op-search", true, words, search)
	try("a message in the job's own words", "browse_act_k3x9", "op-words", false, words, cart)
	try("the same, left for the next call to send", "browse_act_k3x9", "op-left", false, words)
	try("the name on their address", "browse_act_k3x9", "op-name", true, typed("f9", "Test Buyer", "Full name", false))
	try("a form the page didn't vouch for", "browse_act_k3x9", "op-form", false, map[string]any{"click": "c9", "label": "Sign up", "submits": true})
	try("another connection's pages", "browse_act_q1q1", "op-other", false, cart)
	try("a server that isn't a relay", "act_direct", "op-direct", false, cart)
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.mandates SET grants = replace(grants::text, '"within_limits"', '"ask_each_time"')::jsonb WHERE tenant_id = $1 AND id = 'card-buys'`, tenantID); err != nil {
		t.Fatal(err)
	}
	try("once each purchase asks", "browse_act_k3x9", "op-asks", false, cart)
}
