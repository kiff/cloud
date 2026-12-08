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

// An agent reads, on its own Card, the class KIFF refuses on a tool until the
// owner opens it, for a relay tool (planque's browse_act) and a tool on any
// other server alike, and the same call through gateway → permitGate → decide
// is refused for that class: what the Card says and what KIFF decides agree.
// Once the owner opens the class on the Card, the read no longer says closed.
//
// One account on K4's universal classes, switched an hour before its Card
// was signed (no carry-over); one Card granting both tools and opening
// nothing. Both tools are irreversible by "unknown is closed": no rule knows
// either name.
func TestTheCardSaysWhichClassKIFFRefusesUntilTheOwnerOpensIt(t *testing.T) {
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

	tools := func(name string) string {
		f := filepath.Join(t.TempDir(), "tools.json")
		if err := os.WriteFile(f, []byte(`[{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving browse_act behind its transport credential.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving send_note.
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools("send_note"))

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_closed", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "send_note", "url": "http://" + other + "/",
		"tool": "send_note", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
		t.Fatalf("connect send_note: %d %v", code, out)
	}
	card := func(opens []map[string]any) {
		t.Helper()
		var grants []map[string]any
		for _, a := range []string{"act_relay", "send_note"} {
			g := map[string]any{"action": a}
			if opens != nil {
				g["opens"] = opens
			}
			grants = append(grants, g)
		}
		if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-closed", "subject": "agt_closed", "domain": "gateway",
			"grants": grants, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card: %d %v", code, out)
		}
	}
	card(nil)

	rpc := func(method string, params map[string]any) map[string]any {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			raw, _ := json.Marshal(out)
			t.Fatalf("%s: %d %s", method, code, raw)
		}
		return res
	}
	descriptions := func() map[string]string {
		got := map[string]string{}
		for _, tl := range rpc("tools/list", nil)["tools"].([]any) {
			m := tl.(map[string]any)
			got[m["name"].(string)], _ = m["description"].(string)
		}
		return got
	}
	cardText := func() string {
		res := rpc("tools/call", map[string]any{"name": "kiff_card"})
		return res["content"].([]any)[0].(map[string]any)["text"].(string)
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
	const closed = "its irreversible calls are closed on this Card until the owner opens them"

	// The Card read and each tool's line say irreversible is closed.
	d := descriptions()
	text := cardText()
	for _, name := range []string{"act_relay", "send_note"} {
		if !strings.Contains(d[name], closed) {
			t.Errorf("%s's Card line doesn't say it's closed: %q", name, d[name])
		}
		if !strings.Contains(text, "- "+name+": Card card-closed covers this tool ("+closed) {
			t.Errorf("kiff_card doesn't say %s is closed:\n%s", name, text)
		}
	}
	// And KIFF refuses each call for that class: neither reaches its tool.
	for i, c := range []struct{ name, addr string }{{"act_relay", relay}, {"send_note", other}} {
		before := calls(c.addr)
		res := rpc("tools/call", map[string]any{"name": c.name, "arguments": map[string]any{"url": "https://example.test/", "op": fmt.Sprintf("op-closed-%d", i)}})
		raw, _ := json.Marshal(res)
		if res["isError"] != true || !strings.Contains(string(raw), "closed on the agent's Card until the account owner opens it") {
			t.Errorf("%s through the gateway: not refused as closed: %s", c.name, raw)
		}
		if after := calls(c.addr); after != before {
			t.Errorf("%s reached its tool: %d calls, was %d", c.name, after, before)
		}
	}

	// The owner opens irreversible on both grants: the read no longer says closed.
	card([]map[string]any{{"class": "irreversible"}})
	d, text = descriptions(), cardText()
	for _, name := range []string{"act_relay", "send_note"} {
		if strings.Contains(d[name], "closed on this Card") || !strings.Contains(d[name], "Card card-closed covers this tool") {
			t.Errorf("%s, opened: %q", name, d[name])
		}
	}
	if strings.Contains(text, "closed on this Card") {
		t.Errorf("kiff_card, opened:\n%s", text)
	}
}
