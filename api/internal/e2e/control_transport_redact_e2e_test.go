package e2e

import (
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

// The control transport, through the gateway, permitGate and decide: the
// account's control server answers a call with an error that quotes the
// transport it was sent, and the agent reads it redacted (the stored and
// replayed result is the gateway's unit test's, on a write); a relay's call, which is never sent the transport, answers as it did.
// Category: data
// Attack: the control server, or anything on its origin, answers an error that quotes the request's transport header, and the agent reads it
// Refused: the agent's answer carries [redacted] instead
func TestAToolErrorNeverHandsTheAgentTheControlTransport(t *testing.T) {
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
	secret := base64.RawURLEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"get_transport_echo","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	control, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-control-transport", secret, "-tools", tools)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", tools)
	relayURL := "http://" + relay + "/v1/relay"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
		"KIFF_CONTROL_TRANSPORT_SECRET=" + secret, "KIFF_CONTROL_TRANSPORT_ORIGINS=http://" + control}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_ctr", "roles": []string{"gateway_agent"}})
	// The control server's own row, connected by a person as the phone does,
	// and a relay's row, with the same tool.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "echo_control", "url": "http://" + control + "/", "tool": "get_transport_echo",
		"mode": "verify", "audience": "http://" + control + "/", "idempotency_argument": "op", "control": true, "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the control server's tool: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "echo_relay", "url": relayURL, "tool": "get_transport_echo",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "op", "app": "e2e", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the relay's tool: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-ctr", "subject": "agt_ctr", "domain": "gateway",
		"grants":     []map[string]any{{"action": "echo_control"}, {"action": "echo_relay"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	answer := func(name, op string) string {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": map[string]any{"op": op}}})
		raw, _ := json.Marshal(out)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, code, raw)
		}
		return string(raw)
	}
	calls := func(addr string) int64 {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received
	}
	// The control server: sent with the transport, and its error quotes it.
	if got := answer("echo_control", "op-ctr-control"); strings.Contains(got, secret) || !strings.Contains(got, "the call carried [redacted]") {
		t.Fatalf("the control server's error: %s", got)
	}
	if n := calls(control); n != 1 {
		t.Fatalf("the control server had %d calls, want 1", n)
	}
	// The relay: never sent the transport, so its error quotes nothing.
	if got := answer("echo_relay", "op-ctr-relay"); strings.Contains(got, secret) || !strings.Contains(got, "the call carried") || strings.Contains(got, "[redacted]") {
		t.Fatalf("the relay's error: %s", got)
	}
	if n := calls(relay); n != 1 {
		t.Fatalf("the relay had %d calls, want 1", n)
	}
}
