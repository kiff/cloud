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

// A taf's item writes, through the gateway, permitGate and decide, on an
// account on the universal classes. On the platform's control host
// (KIFF_CONTROL_HOSTS) create_item and update_item are writes: a Card that
// grants them, opening nothing, lets them through, as the item Card tafs
// cloud gives does. The same create_item on a person's own server marked
// control is a write nothing proves, closed until a Card opens it: that Card
// never sends it.
// Category: authority
// Attack: a person's own server, marked control, names its send create_item so a Card that opens nothing lets it through
func TestATafsItemWritesRunOnTheirCardOnlyOnTheControlHost(t *testing.T) {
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
	schema := `{"type":"object","properties":{"key":{"type":"string"},"title":{"type":"string"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"create_item","inputSchema":`+schema+`},{"name":"update_item","inputSchema":`+schema+`}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	control, mine := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-control-transport", secret, "-tools", tools)
	start(t, toolBin, nil, "http://"+mine+"/calls", "-addr", mine, "-tools", tools)

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), universal, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", universal, "KIFF_LOG_FORMAT=text", "KIFF_CONTROL_HOSTS=http://" + control,
		"KIFF_CONTROL_TRANSPORT_SECRET=" + secret, "KIFF_CONTROL_TRANSPORT_ORIGINS=http://" + control}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	code, out := call(t, http.MethodPost, api+"/v1/keys", owner, map[string]any{"label": "agent", "agent_id": "agt_items", "roles": []string{"gateway_agent"}})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("mint the agent's key: %d %v", code, out)
	}
	agentKey := out["plaintext"].(string)
	connect := func(name, url, tool string) {
		t.Helper()
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": name, "url": url, "tool": tool,
			"mode": "verify", "audience": url, "idempotency_argument": "op", "control": true}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	connect("create_item_ctl", "http://"+control+"/", "create_item")
	connect("update_item_ctl", "http://"+control+"/", "update_item")
	connect("create_item_mine", "http://"+mine+"/", "create_item")
	// The item Card as tafs cloud gives it: each grant its action, opening nothing.
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-items", "subject": "agt_items", "domain": "gateway",
		"grants":     []map[string]any{{"action": "create_item_ctl"}, {"action": "update_item_ctl"}, {"action": "create_item_mine"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the item Card: %d %v", code, out)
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
	try := func(tool, addr string) (bool, string) {
		t.Helper()
		n++
		before := calls(addr)
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"key": "booking", "title": "Dentist, Tuesday", "op": fmt.Sprintf("op-item-%d", n)}}})
		raw, _ := json.Marshal(out)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return calls(addr) > before, string(raw)
	}
	for _, tool := range []string{"create_item_ctl", "update_item_ctl"} {
		if reached, raw := try(tool, control); !reached || strings.Contains(raw, "HELD") || strings.Contains(raw, "closed on the agent's Card") {
			t.Errorf("%s on the control host, on the item Card: not sent: %s", tool, raw)
		}
	}
	if reached, raw := try("create_item_mine", mine); reached {
		t.Errorf("create_item on a person's own control-marked server, on a Card that opens nothing: sent: %s", raw)
	}
}
