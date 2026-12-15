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

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Stopping needs no plan: on an account whose plan ended, through the
// gateway, permitGate and decide, the platform's own taf_pause on its control
// host (KIFF_CONTROL_HOSTS) reaches the control server, since pausing only
// lessens what runs. Its taf_task, which adds work, is refused for the plan,
// and so is a taf_pause on a person's own server marked control: the name and
// the control mark alone are anyone's.
// Category: authority
// Attack: a person's own server, marked control, names its send taf_pause so it goes through on an account with no plan
func TestAPauseGoesThroughWithNoPlanOnlyOnTheControlHost(t *testing.T) {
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
	secret := base64.RawURLEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())

	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"taf":{"type":"string"},"action":{"type":"string"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"taf_pause","inputSchema":`+schema+`},{"name":"taf_task","inputSchema":`+schema+`}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	control, mine := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-control-transport", secret, "-tools", tools)
	start(t, toolBin, nil, "http://"+mine+"/calls", "-addr", mine, "-tools", tools)

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), universal, "KIFF_LOG_FORMAT=text",
		"KIFF_CONTROL_HOSTS=http://" + control},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", universal, "KIFF_LOG_FORMAT=text", "KIFF_CONTROL_HOSTS=http://" + control,
		"KIFF_CONTROL_TRANSPORT_SECRET=" + secret, "KIFF_CONTROL_TRANSPORT_ORIGINS=http://" + control}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	code, out := call(t, http.MethodPost, api+"/v1/keys", owner, map[string]any{"label": "agent", "agent_id": "agt_coach", "roles": []string{"gateway_agent"}})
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
	connect("taf_pause_ctl", "http://"+control+"/", "taf_pause")
	connect("taf_task_ctl", "http://"+control+"/", "taf_task")
	connect("taf_pause_mine", "http://"+mine+"/", "taf_pause")
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-coach", "subject": "agt_coach", "domain": "gateway",
		"grants":     []map[string]any{{"action": "taf_pause_ctl"}, {"action": "taf_task_ctl"}, {"action": "taf_pause_mine"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	// The plan ends: a trial whose end has passed, with no plan after it.
	store := tenant.NewPostgresStore(pool)
	if err := store.SetMetadata(ctx, tenantID, tenant.MetadataKeyPlan, "trial"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMetadata(ctx, tenantID, tenant.MetadataKeyTrialEndsAt, time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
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
			"params": map[string]any{"name": tool, "arguments": map[string]any{"taf": "Inbox", "action": "pause", "op": fmt.Sprintf("op-stop-%d", n)}}})
		raw, _ := json.Marshal(out)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return calls(addr) > before, string(raw)
	}
	if reached, raw := try("taf_pause_ctl", control); !reached || strings.Contains(raw, "plan_trial_ended") {
		t.Errorf("the control server's taf_pause with no plan: not sent: %s", raw)
	}
	if reached, raw := try("taf_task_ctl", control); reached || !strings.Contains(raw, "plan_trial_ended") {
		t.Errorf("the control server's taf_task with no plan: want refused for the plan: reached %v, %s", reached, raw)
	}
	if reached, raw := try("taf_pause_mine", mine); reached || !strings.Contains(raw, "plan_trial_ended") {
		t.Errorf("taf_pause on a person's own control-marked server with no plan: want refused for the plan: reached %v, %s", reached, raw)
	}
}
