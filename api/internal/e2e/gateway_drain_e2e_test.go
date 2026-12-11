package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A gateway told to stop (SIGTERM, as systemd stops it on a deploy) lets
// the calls it's forwarding finish, through the gateway, permitGate and
// decide: a relay's call and a non-relay call, each at its tool when the
// signal comes, answer the agent in full, a new call is no longer taken, and
// the process exits cleanly once they have.
func TestAStoppedGatewayFinishesTheCallsInFlight(t *testing.T) {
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
	if err := os.WriteFile(tools, []byte(`[{"name":"get_slow","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", tools)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", tools)
	relayURL := "http://" + relay + "/v1/relay"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	gwProc := start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_drain", "roles": []string{"gateway_agent"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "slow_direct", "url": "http://" + direct + "/", "tool": "get_slow",
		"mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "op", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the direct tool: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "slow_relay", "url": relayURL, "tool": "get_slow",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "op", "app": "e2e", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the relay's tool: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-drain", "subject": "agt_drain", "domain": "gateway",
		"grants":     []map[string]any{{"action": "slow_direct"}, {"action": "slow_relay"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	received := func(addr string) int64 {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			return -1
		}
		defer resp.Body.Close()
		var c struct{ Received int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received
	}
	answers := map[string]chan string{"slow_direct": make(chan string, 1), "slow_relay": make(chan string, 1)}
	for name, ch := range answers {
		// Sent from their own goroutines, so a cut call is reported here,
		// never failed from off the test's goroutine.
		go func(name string, ch chan string) {
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": name, "arguments": map[string]any{"op": "op-" + name}}})
			req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+agentKey)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				ch <- "cut: " + err.Error()
				return
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			ch <- resp.Status + " " + string(raw)
		}(name, ch)
	}
	// Both are at their tools (each takes three seconds there): stop the gateway.
	deadline := time.Now().Add(10 * time.Second)
	for received(direct) < 1 || received(relay) < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("the calls never reached their tools: direct %d, relay %d", received(direct), received(relay))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := gwProc.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- gwProc.Wait() }()
	time.Sleep(300 * time.Millisecond)
	// A new call isn't taken once the gateway is stopping.
	if resp, err := http.Get(gw + "/healthz"); err == nil {
		resp.Body.Close()
		t.Fatalf("the stopping gateway took a new request: %d", resp.StatusCode)
	}
	for name, ch := range answers {
		select {
		case got := <-ch:
			if !strings.Contains(got, "slow read answered") || strings.Contains(got, `"isError":true`) {
				t.Errorf("%s, in flight at the stop: %s", name, got)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s never answered", name)
		}
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Errorf("the gateway's exit: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("the gateway didn't exit after its calls answered")
	}
}
