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
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// With the switch on, planque's browse_act is classed by its steps: a call
// whose steps fill, select, check, click without submitting, scroll or go back
// is a write and runs on a Card that opens nothing, while a step that submits
// leaves it irreversible, refused until the owner opens that class. A tool of
// the same name on a server that isn't a planque relay is never classed by its
// steps. Each call goes through gateway → permitGate → decide.
//
// One account on K4's universal classes, switched an hour before its Card was
// signed (no carry-over); one Card granting both connections and opening
// nothing.
func TestOnlyPlanquesBrowseActIsAWriteWhenNoStepSubmits(t *testing.T) {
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
	if err := os.WriteFile(tools, []byte(`[{"name":"browse_act","inputSchema":{"type":"object","properties":{"steps":{"type":"array"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// The stand-in planque, serving browse_act behind its transport credential.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving a tool of the same name.
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools)

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=http://" + relay, universal, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_BROWSE_ACT_STEPS=on", universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_steps", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_other", "url": "http://" + other + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
		t.Fatalf("connect the other browse_act: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-steps", "subject": "agt_steps", "domain": "gateway",
		"grants":     []map[string]any{{"action": "act_relay"}, {"action": "act_other"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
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
	act := func(name, op string, steps []map[string]any) (map[string]any, string) {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": map[string]any{"steps": steps, "op": op}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s %s: %d %s", name, op, code, raw)
		}
		return res, string(raw)
	}
	const closed = "closed on the agent's Card until the account owner opens it"
	fill := []map[string]any{{"fill": "e3", "label": "Search", "value": "boots"}, {"click": "e4", "label": "Next", "submits": false}, {"scroll": "down"}}
	submit := []map[string]any{{"fill": "e3", "label": "Search", "value": "boots"}, {"click": "e5", "label": "Pay", "submits": true}}

	for _, c := range []struct {
		name, addr, op string
		steps          []map[string]any
		runs           bool
	}{
		{"act_relay", relay, "op-fill", fill, true},      // planque's, nothing submits: a write, it runs
		{"act_relay", relay, "op-submit", submit, false}, // planque's, a step submits: irreversible, closed
		{"act_other", other, "op-other", fill, false},    // not planque's: irreversible as unknown, closed
	} {
		before := calls(c.addr)
		res, raw := act(c.name, c.op, c.steps)
		after := calls(c.addr)
		if c.runs {
			// KIFF let it through and it reached its tool (the stand-in's
			// own answer isn't what's tested).
			if !strings.Contains(raw, `"sent":"yes","state":"forwarded"`) || after == before {
				t.Errorf("%s %s: should run as a write: %s (calls %d → %d)", c.name, c.op, raw, before, after)
			}
			continue
		}
		if res["isError"] != true || !strings.Contains(raw, closed) {
			t.Errorf("%s %s: not refused as closed: %s", c.name, c.op, raw)
		}
		if after != before {
			t.Errorf("%s %s reached its tool: %d calls, was %d", c.name, c.op, after, before)
		}
	}
}
