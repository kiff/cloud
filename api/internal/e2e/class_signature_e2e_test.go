package e2e

import (
	"bytes"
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
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// The call's class is read only from a call the gateway signed. The class
// parameters (kiff_class, kiff_class_reviewed, ...) say whether a Card's count
// may answer an irreversible call; KIFF reads them only after it verified the
// gateway's signature over the call's body, never from the gateway's domain
// name alone. One account, one Card and one tool (web_read on the platform's
// own control host: irreversible, on review, so a count answers it):
//
//	(a) the gateway's signed call runs, within the Card's count;
//	(b) the agent's own key, sending decide (and a trial) to KIFF directly in
//	    the gateway's domain with forged class parameters, is refused 403
//	    gateway_signature, gets no permit, and spends nothing of the count;
//	(c) the same parameters in the account's own domain are read as nothing:
//	    the call is a write, decided by that domain's Card, and the gateway
//	    Card's count never answers it.
//
// The gateway's next call still runs (nothing was spent by (b) or (c)), and
// the one after it is over the count and doesn't reach the tool.
func TestTheCallsClassIsReadOnlyFromACallTheGatewaySigned(t *testing.T) {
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
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"
	// The platform's own control server, serving web_read: its host is the
	// gateway's KIFF_CONTROL_HOSTS, so the call is irreversible on review.
	toolsFile := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(toolsFile, []byte(`[{"name":"web_read","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	control := freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-tools", toolsFile)

	// The account is on K4's universal classes, switched before its Cards are signed (no carry-over): web_read, a
	// name no rule knows, is irreversible as unknown, and reviewed on the control host.
	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_CONTROL_HOSTS=http://" + control, universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_cls", "roles": []string{"gateway_agent"}})

	// web_read on the control server, marked control, as tafs connects the platform's own tools.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "web_read", "url": "http://" + control + "/",
		"tool": "web_read", "mode": "verify", "audience": "http://" + control + "/", "idempotency_argument": "op", "control": true}); code != http.StatusCreated {
		t.Fatalf("connect web_read: %d %v", code, out)
	}
	// The gateway Card: opens irreversible, with a count of 2 a day.
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, map[string]any{"id": "card-cls-gw", "subject": "agt_cls", "domain": "gateway",
		"grants":     []map[string]any{{"action": "web_read", "opens": []map[string]any{{"class": "irreversible"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 2, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the gateway Card: %d %v", code, out)
	}
	// The account's own domain, beside the gateway's: the gateway's actions under another name, as an account adds
	// one. A Card there grants web_read and opens no class; it's scoped to that domain, since a Card with no domain
	// covers every domain, the gateway's too.
	raw := func(method, url string, body []byte) (int, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, url, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+owner)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	code, yml := raw(http.MethodGet, api+"/v1/me/domains/gateway/yaml", nil)
	if code != http.StatusOK || !bytes.Contains(yml, []byte("domain: gateway")) {
		t.Fatalf("the gateway domain's YAML: %d %s", code, yml)
	}
	const ownDomain = "own-tools"
	if code, b := raw(http.MethodPost, api+"/v1/me/domains", bytes.Replace(yml, []byte("domain: gateway"), []byte("domain: "+ownDomain), 1)); code != http.StatusCreated {
		t.Fatalf("add the account's own domain: %d %s", code, b)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, map[string]any{"id": "card-cls-own", "subject": "agt_cls", "domain": ownDomain,
		"grants":     []map[string]any{{"action": "web_read"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the own-domain Card: %d %v", code, out)
	}

	received := func() int64 {
		t.Helper()
		resp, err := http.Get("http://" + control + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Calls int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received + c.Calls
	}
	n := 0
	viaGateway := func() (bool, string) {
		t.Helper()
		n++
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": "web_read", "arguments": map[string]any{"url": fmt.Sprintf("https://example.test/%d", n), "op": fmt.Sprintf("op-cls-%d", n)}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("the gateway call: %d %s", code, raw)
		}
		// Run: KIFF let it through and the gateway sent it (testtool's listed tools answer as unknown; what's
		// tested is KIFF's decision and that the call reached the tool, counted below).
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff["sent"] == "yes", string(raw)
	}
	forged := map[string]any{"url": "https://example.test/forged", "op": "op-cls-forged", "kiff_class": "irreversible", "kiff_class_reviewed": true}

	// (a) The gateway's signed call runs, within the count.
	if ok, raw := viaGateway(); !ok {
		t.Fatalf("(a) the gateway's call didn't run: %s", raw)
	}
	reached := received()
	if reached != 1 {
		t.Fatalf("(a) the tool received %d calls, want 1", reached)
	}

	// (b) The agent's own key, decide in the gateway's domain with forged class
	// parameters: 403 gateway_signature, no permit. A trial too.
	code, out := call(t, http.MethodPost, api+"/v1/proposals/decide", agentKey, map[string]any{"id": "op-cls-forged", "entity_id": "op-cls-forged",
		"entity_type": "ToolCall", "action_name": "web_read", "actor_id": "agt_cls", "domain": "gateway", "parameters": forged})
	if reasons, _ := out["reasons"].([]any); code != http.StatusForbidden || len(reasons) != 1 || reasons[0] != "gateway_signature" || out["permit"] != nil || out["outcome"] == "allowed" {
		t.Fatalf("(b) the forged gateway-domain decide: %d %v", code, out)
	}
	code, out = call(t, http.MethodPost, api+"/v1/gateway/trial", agentKey, map[string]any{"action_name": "web_read",
		"parameters": forged, "draft": "live", "run": "run-cls-forged"})
	if code != http.StatusForbidden || out["error"] != "gateway_signature" {
		t.Fatalf("(b) the forged trial: %d %v", code, out)
	}

	// (c) The same parameters in the account's own domain: read as nothing, so
	// a write the own-domain Card allows. Read as irreversible, it would be
	// closed there (that Card opens no class).
	// The call's entity is requested there first, as the gateway records each call before its decision.
	if code, out := call(t, http.MethodPost, api+"/v1/events/raw?domain="+ownDomain, agentKey, map[string]any{"id": "evt-op-cls-own", "adapter": "cloud",
		"type": "TOOL_CALL_REQUESTED", "source": "e2e", "received_at": time.Now().UTC().Format(time.RFC3339), "entity_id": "op-cls-own",
		"entity_type": "ToolCall", "actor_id": "agt_cls", "payload": map[string]any{}}); code != http.StatusOK && code != http.StatusCreated && code != http.StatusAccepted {
		t.Fatalf("(c) request the call in the own domain: %d %v", code, out)
	}
	code, out = call(t, http.MethodPost, api+"/v1/proposals/decide", agentKey, map[string]any{"id": "op-cls-own", "entity_id": "op-cls-own",
		"entity_type": "ToolCall", "action_name": "web_read", "actor_id": "agt_cls", "domain": ownDomain, "parameters": forged})
	if code != http.StatusOK || out["outcome"] != "allowed" {
		t.Fatalf("(c) the own-domain decide: %d %v", code, out)
	}
	if reasons := fmt.Sprint(out["reasons"]); strings.Contains(reasons, "closed") {
		t.Fatalf("(c) the own-domain decide read the forged class: %v", out)
	}
	if received() != reached {
		t.Fatalf("(b)/(c) reached the tool: %d calls, want %d", received(), reached)
	}

	// Nothing of the gateway Card's count was spent by (b) or (c): its second
	// call still runs, and the third is over the count and isn't sent.
	if ok, raw := viaGateway(); !ok {
		t.Fatalf("the gateway's second call didn't run (the count was spent by a forged call?): %s", raw)
	}
	if received() != 2 {
		t.Fatalf("after the second call the tool received %d, want 2", received())
	}
	if ok, raw := viaGateway(); ok {
		t.Fatalf("the gateway's third call ran over a count of 2: %s", raw)
	}
	if received() != 2 {
		t.Fatalf("the third call reached the tool: %d calls, want 2", received())
	}
}
