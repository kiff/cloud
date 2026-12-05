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

// The account's control server takes a verify-mode call only with the secret
// it shares with the gateway alone, so a permit decided on an agent's own call
// and presented straight to it is refused. Through the shipped binaries: the
// gateway sends the control transport to the origin its config names, and
// only there. A relay's permit call and the control server's call both go
// through the gateway, the permit gate and decide; a server at another origin
// that asks for the transport never gets it, so it isn't even connected.
func TestTheControlTransportReachesOnlyTheControlServer(t *testing.T) {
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

	control, other, relay := freeAddr(t), freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-control-transport", secret)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-control-transport", secret)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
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
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_ct", "roles": []string{"gateway_agent"}})

	connect := func(as, name, url string, control bool) {
		t.Helper()
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", as, map[string]any{"name": name, "url": url, "tool": "refund",
			"mode": "verify", "audience": url, "idempotency_argument": "idempotency_key", "control": control}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	// The control server's own row, and a row someone connected at the same
	// origin without control: listing it carries the transport, its calls don't.
	// The control server's rows are connected by a person, as the phone does.
	connect(owner, "refund_control", "http://"+control+"/", true)
	// A door-style row: the control server's other MCP path (a taf's door
	// tools), connected as the control server's own, gets the transport too.
	connect(owner, "door_send_ct", "http://"+control+"/v1/doors/mcp", true)
	connect(ownerKey, "refund_beside", "http://"+control+"/", false)
	// A server at another origin that asks for the transport never gets it:
	// it can't even be listed, so it's never connected.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "refund_other", "url": "http://" + other + "/", "tool": "refund",
		"mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "idempotency_key"}); code == http.StatusCreated || strings.Contains(fmt.Sprint(out), secret) {
		t.Fatalf("connect at another origin: %d %v", code, out)
	}
	connect(connector, "refund_relay", relayURL, false)
	// Every account is on K4's universal classes: a refund moves money, so the
	// Card opens it on each row, and what's tested is the transport alone.
	money := []map[string]any{{"class": "money"}}
	card := map[string]any{"id": "card-ct", "subject": "agt_ct", "domain": "gateway",
		"grants": []map[string]any{{"action": "refund_control", "opens": money}, {"action": "refund_beside", "opens": money},
			{"action": "refund_relay", "opens": money}, {"action": "door_send_ct", "opens": money}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	callTool := func(name, op string) (bool, string) {
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": map[string]any{"order": "o-" + op, "amount_eur": 5, "idempotency_key": op}}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		isErr, _ := res["isError"].(bool)
		return !isErr, strings.Join(texts, " | ")
	}
	// A refund moves money, so its owner approves each call once; the same
	// operation is then sent, and what's tested is how it reaches its tool.
	approved := func(name, op string) (bool, string) {
		t.Helper()
		if ok, text := callTool(name, op); ok || !strings.HasPrefix(text, "HELD:") {
			t.Fatalf("%s, before its owner's approval: %v %s", name, ok, text)
		}
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Exceptions []struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		if len(page.Exceptions) != 1 || page.Exceptions[0].Action != name {
			t.Fatalf("%s's hold: %+v", name, page.Exceptions)
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+page.Exceptions[0].ID+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve %s: %d %v", name, code, out)
		}
		return callTool(name, op)
	}
	if ok, text := approved("refund_control", "op-ct-control"); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the control server's call: %v %s", ok, text)
	}
	if ok, text := approved("door_send_ct", "op-ct-door"); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the door-style row's call: %v %s", ok, text)
	}
	if ok, text := approved("refund_relay", "op-ct-relay"); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the relay's call: %v %s", ok, text)
	}
	if ok, text := approved("refund_beside", "op-ct-beside"); ok || strings.Contains(text, secret) {
		t.Fatalf("a row that isn't the control server's own got through, or was told the transport: %v %s", ok, text)
	}
	// Each went through the permit gate with its own audience.
	for _, aud := range []string{"http://" + control + "/", "http://" + control + "/v1/doors/mcp", relayURL} {
		var minted bool
		if err := pool.QueryRow(ctx, `SELECT permit_jti IS NOT NULL FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND audience = $2`, tenantID, aud).Scan(&minted); err != nil || !minted {
			t.Fatalf("the permit for %s: %v %v", aud, minted, err)
		}
	}
	// What reached each tool: the control server two calls (its own row and
	// the door-style row), the relay one (the row beside the control server's
	// was refused at its door), the other origin none.
	for addr, want := range map[string]int{control: 2, relay: 1, other: 0} {
		var calls struct{ Calls int }
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		resp.Body.Close()
		if calls.Calls != want {
			t.Fatalf("%s's tool received %d calls, want %d", addr, calls.Calls, want)
		}
	}
}
