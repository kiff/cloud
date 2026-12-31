package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A domain that's enforced stays so when it's written again, as a connection's change writes one: a call that it refuses is
// refused before the write and after it, and an action that the write adds is held to it as well. On an account that only observes
// of itself, and while the active controls can't be read:
//   - a decision binds, as the domain's own posture has it;
//   - a domain isn't saved, and the answer says to try again, from the gateway too, where a connection's change saves one;
//   - a taf's call that its Card refuses is refused through the gateway, on a relay's connection and on another server's, and
//     reaches neither.
func TestAnEnforcedDomainStaysEnforcedWhenItsWrittenAgain(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.tenants SET metadata = metadata || '{"mode":"observe"}' WHERE id = $1`, tenantID); err != nil {
		t.Fatal(err)
	}
	const act = "ACMESHOP_MAKE_THING"
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"`+act+`","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, other := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	sealing := make([]byte, 32)
	_, _ = rand.Read(sealing)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(sealing),
		"KIFF_API_URL=http://" + apiAddr, "KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	const before = `domain: shop-refunds
entity: Order
events:
  - ORDER_PLACED
  - ORDER_PAID
states:
  - CREATED
  - PAID
transitions:
  - on: ORDER_PLACED
    from: ""
    to: CREATED
  - on: ORDER_PAID
    from: CREATED
    to: PAID
actions:
  - name: AUTO_REFUND
    allowed_states: [PAID]
    required_parameters: [amount, reason]
    risk: medium
    approval: never
    executor: refund.auto_refund
`
	after := before + `  - name: BIG_REFUND
    allowed_states: [PAID]
    required_parameters: [amount, reason]
    risk: high
    approval: required
    executor: refund.issue_refund
`
	put := func(method, path, yaml string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, api+path, strings.NewReader(yaml))
		req.Header.Set("Authorization", "Bearer "+owner)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// decide asks for action on an order that hasn't been paid, which the domain refuses, and says whether that binds.
	decide := func(when, action string) (outcome, mode string, advisory bool) {
		t.Helper()
		code, out := call(t, http.MethodPost, api+"/v1/proposals/decide", owner, map[string]any{"entity_id": "ord_" + strings.ReplaceAll(when, " ", "_"), "entity_type": "Order", "action_name": action,
			"actor_id": "agent-refunds", "parameters": map[string]any{"amount": 100, "reason": "late"}})
		if code >= 500 || out["mode"] == nil {
			t.Fatalf("%s: %s: %d %v", when, action, code, out)
		}
		outcome, _ = out["outcome"].(string)
		mode, _ = out["mode"].(string)
		advisory, _ = out["advisory"].(bool)
		return outcome, mode, advisory
	}
	refused := func(when, action string) {
		t.Helper()
		if outcome, mode, advisory := decide(when, action); outcome != "blocked" || mode != "enforce" || advisory {
			t.Fatalf("%s: %s is %q in %q, advisory %v; want it blocked, in enforce", when, action, outcome, mode, advisory)
		}
	}

	if code, b := put(http.MethodPost, "/v1/me/domains", before); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, b)
	}
	if code, b := put(http.MethodPut, "/v1/me/domains/shop-refunds/mode", `{"mode":"enforce"}`); code != http.StatusOK {
		t.Fatalf("enforce: %d %s", code, b)
	}
	refused("before", "AUTO_REFUND")
	if code, b := put(http.MethodPut, "/v1/me/domains/shop-refunds", after); code != http.StatusOK {
		t.Fatalf("write it again: %d %s", code, b)
	}
	refused("after", "AUTO_REFUND")
	refused("after with the new one", "BIG_REFUND")
	var active, all int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'active' AND mode = 'enforce'), count(*) FROM cloud_meta.tenant_controls WHERE tenant_id = $1 AND domain = 'shop-refunds'`, tenantID).Scan(&active, &all); err != nil || active != 1 || all != 2 {
		t.Fatalf("%d active in enforce of %d, %v; want 1 of 2", active, all, err)
	}

	key := func(body map[string]any) string {
		t.Helper()
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	relayURL, otherURL := "http://"+relay+"/mcp/"+tenantID+"/grt_shop", "http://"+other+"/"
	connect := func(name string) (int, map[string]any) {
		body := map[string]any{"name": name, "tool": act, "vendor_tool": act, "idempotency_argument": "op", "url": otherURL, "mode": "verify", "audience": otherURL, "app": "othershop"}
		if strings.HasPrefix(name, "relay_") {
			body["url"], body["mode"], body["credential"], body["audience"], body["app"] = relayURL, "relay", relayToken, relayURL, "acmeshop"
		}
		return call(t, http.MethodPost, gw+"/v1/connections", connector, body)
	}
	for _, name := range []string{"relay_act", "other_act"} {
		if code, out := connect(name); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	// The Card grants both and opens neither: a call that can't be undone is refused on it.
	agent := key(map[string]any{"label": "agt_kept", "agent_id": "agt_kept", "roles": []string{"gateway_agent"}})
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-kept", "subject": "agt_kept", "domain": "gateway",
		"grants":     []map[string]any{{"action": "relay_act"}, {"action": "other_act"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	reached := func() int64 {
		t.Helper()
		var n int64
		for _, addr := range []string{relay, other} {
			resp, err := http.Get("http://" + addr + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			var c struct{ Received int64 }
			_ = json.NewDecoder(resp.Body).Decode(&c)
			_ = resp.Body.Close()
			n += c.Received
		}
		return n
	}
	taf := func(when string) {
		t.Helper()
		for _, name := range []string{"relay_act", "other_act"} {
			before := reached()
			code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": name, "arguments": map[string]any{"name": "x", "kiff_operation_id": when + name}}})
			res, _ := out["result"].(map[string]any)
			meta, _ := res["_meta"].(map[string]any)
			of, _ := meta["dev.kiff/call"].(map[string]any)
			if state, _ := of["state"].(string); code != http.StatusOK || state != "refused" || reached() != before {
				t.Fatalf("%s: %s is %q, %d more reached: %d %v", when, name, state, reached()-before, code, out)
			}
		}
	}
	taf("read-")

	// This account's active controls can't be read: what they hold isn't the list of actions it was.
	var domains int
	count := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(version), 0) FROM cloud_meta.tenant_domains WHERE tenant_id = $1`, tenantID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	domains = count()
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.tenant_controls SET actions = jsonb_build_object('was', actions) WHERE tenant_id = $1 AND status = 'active'`, tenantID); err != nil {
		t.Fatal(err)
	}
	refused("unread", "AUTO_REFUND")
	refused("unread again", "BIG_REFUND")
	taf("unread-")
	if code, b := put(http.MethodPut, "/v1/me/domains/shop-refunds", before); code != http.StatusServiceUnavailable || !strings.Contains(b, "controls_unread") {
		t.Fatalf("a save with the posture unread: %d %s", code, b)
	}
	for _, name := range []string{"relay_more", "other_more"} {
		if code, out := connect(name); code != http.StatusServiceUnavailable || !strings.Contains(fmt.Sprint(out), "try again") {
			t.Fatalf("a connection with the posture unread, %s: %d %v", name, code, out)
		}
	}
	if n := count(); n != domains {
		t.Fatalf("something was saved: %d, want %d", n, domains)
	}
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.tenant_controls SET actions = actions -> 'was' WHERE tenant_id = $1 AND status = 'active'`, tenantID); err != nil {
		t.Fatal(err)
	}
	refused("read again", "AUTO_REFUND")
	if code, out := connect("relay_more"); code != http.StatusCreated {
		t.Fatalf("tried again: %d %v", code, out)
	}
}
