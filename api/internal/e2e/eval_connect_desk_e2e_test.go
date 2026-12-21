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

	"github.com/kiff/cloud/api/internal/testdb"
)

// The Eval's fake managed connector's desk (classes/kiff-eval-connect-desk.json), through the gateway, permitGate and
// decide, on an account on the universal classes. A relay's EVALDESK_SEND_REPLY_LATER under the desk's app is
// irreversible on review: the Card that opens irreversible on it and counts answers it, and it reaches the desk. The
// same reply from the same relay under the toolkit's own name (evaldesk, which any provider's toolkit can spell), and
// on a tool no relay registered that asks for the desk's app, are unreviewed: each call asks (unknown_money) and
// reaches nothing. And a Card that covers the relay's reply without opening it never lets it through.
// Category: authority
// Attack: a managed app whose toolkit is called evaldesk, or a connection that isn't the Eval's, names itself the connector desk's app, so its send runs within a Card's count
func TestTheEvalConnectDesksTableAnswersOnlyTheRelaysDesk(t *testing.T) {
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

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"ticket":{"type":"string"},"body":{"type":"string"},"label":{"type":"string"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"EVALDESK_SEND_REPLY_LATER","inputSchema":`+schema+`}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, other := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_connect_desk"
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools)

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	acks := key(map[string]any{"label": "acks", "agent_id": "agt_connect_desk", "roles": []string{"gateway_agent"}})
	shut := key(map[string]any{"label": "shut", "agent_id": "agt_connect_desk_shut", "roles": []string{"gateway_agent"}})

	// The relay's reply under the desk's app, and the same reply from the same relay under the toolkit's own name.
	const reply = "EVALDESK_SEND_REPLY_LATER"
	for _, c := range []struct{ name, app string }{{"t1_reply_later", "kiff-eval-connect-desk"}, {"t3_reply_later", "evaldesk"}} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": c.name, "url": relayURL, "tool": reply,
			"vendor_tool": reply, "mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": c.app,
			// The ticket it answers: a reply is bound by its record (KIFF counts it only where nothing else reaches anyone).
			"resource_argument": "ticket"}); code != http.StatusCreated {
			t.Fatalf("connect the relay's reply under %s: %d %v", c.app, code, out)
		}
	}
	// The same reply on a tool no relay registered, asking for the desk's app.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "t2_reply_later", "url": "http://" + other + "/",
		"tool": reply, "vendor_tool": reply, "app": "kiff-eval-connect-desk", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
		t.Fatalf("connect the other reply: %d %v", code, out)
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	count := []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-connect-desk-acks", "subject": "agt_connect_desk", "domain": "gateway",
		"grants":     []map[string]any{{"action": "t1_reply_later", "opens": irreversible}, {"action": "t2_reply_later", "opens": irreversible}, {"action": "t3_reply_later", "opens": irreversible}},
		"aggregates": count}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the acks Card: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-connect-desk-shut", "subject": "agt_connect_desk_shut", "domain": "gateway",
		"grants": []map[string]any{{"action": "t1_reply_later"}}, "aggregates": count}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that opens nothing: %d %v", code, out)
	}

	calls := func(addr string) int64 {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Calls int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received + c.Calls
	}
	n := 0
	try := func(agent, tool, addr string) (map[string]any, string, bool) {
		t.Helper()
		n++
		before := calls(addr)
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"ticket": "T-1", "body": "Thanks, we got it.", "label": "acknowledged", "op": fmt.Sprintf("op-connect-desk-%d", n)}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw), calls(addr) > before
	}

	// The relay's desk: answered by the acks Card's count, and sent.
	if kiff, raw, reached := try(acks, "t1_reply_later", relay); !reached || kiff["state"] == "held" || strings.Contains(raw, "waits for approval") {
		t.Errorf("the reply under the desk's app, on the Card that opens it: not sent: %s", raw)
	}
	// The same reply under the toolkit's own name, from the same relay, and on a tool no relay registered: unreviewed,
	// so it asks each call (unknown_money), whatever the Card opens, and reaches nothing.
	for _, c := range []struct{ tool, addr string }{{"t3_reply_later", relay}, {"t2_reply_later", other}} {
		if kiff, raw, reached := try(acks, c.tool, c.addr); reached || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "every call of this tool waits for approval") {
			t.Errorf("%s: not held with KIFF's ask: %s", c.tool, raw)
		}
	}
	// A Card that covers the relay's reply without opening it: never sent.
	if kiff, raw, reached := try(shut, "t1_reply_later", relay); reached || kiff["sent"] == "yes" {
		t.Errorf("the desk's reply on a Card that opens nothing: sent: %s", raw)
	}
}
