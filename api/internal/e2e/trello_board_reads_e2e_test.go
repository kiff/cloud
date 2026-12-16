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

// Trello's list of a member's boards, as planque serves it under the taf's
// own name (trello_list_boards) with its read-only mark, is a read by its
// reviewed row: through the gateway, permitGate and decide, under a Card that
// grants it with a count and opens nothing, it reaches its tool on a relay's
// call (permit mode, on one of planque's grants) and on a verified call to
// the relay. The same tool on a sealed connection keeps no app, so no row
// reaches it: it stays irreversible and closed. The member's own profile
// read, which has no row, stays raised and closed. A call that sends an
// argument the tool's input doesn't name is classed as without the row, and
// closed. Nothing closed reaches its tool.
func TestTrellosBoardListIsAReadOnEveryRelayedCall(t *testing.T) {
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
	direct, relay, grant := freeAddr(t), freeAddr(t), freeAddr(t)
	// Trello's two reads as planque registers them: read-only, each input
	// closed (additionalProperties false).
	const boards, me = "TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER", "TRELLO_GET_MEMBERS_ME"
	extra := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(extra, []byte(`[
		{"name":"`+boards+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"idMember":{"type":"string"},"filter":{"type":"string"},"fields":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+me+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"fields":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", extra)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", extra)
	relayURL := "http://" + relay + "/v1/relay"
	// One of planque's grants: relayed to <planque>/mcp/<account>/<grant>.
	start(t, toolBin, nil, "http://"+grant+"/calls", "-addr", grant, "-token", relayToken, "-tools", extra)
	grantURL := "http://" + grant + "/mcp/" + tenantID + "/grt_leads"
	planques := "KIFF_PLANQUE_URLS=http://" + relay + ",http://" + grant

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques,
		universal, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", planques, universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_leads", "roles": []string{"gateway_agent"}})

	connect := func(by string, body map[string]any) {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", by, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", body["name"], code, out)
		}
	}
	// The taf's own names, as Coach's request gives them on planque's grant.
	connect(connector, map[string]any{"name": "trello_list_boards", "url": grantURL, "tool": boards, "vendor_tool": boards, "mode": "relay", "credential": relayToken,
		"audience": grantURL, "idempotency_argument": "idempotency_key", "app": "trello", "read_only": true})
	connect(connector, map[string]any{"name": "trello_me", "url": grantURL, "tool": me, "vendor_tool": me, "mode": "relay", "credential": relayToken,
		"audience": grantURL, "idempotency_argument": "idempotency_key", "app": "trello", "read_only": true})
	connect(connector, map[string]any{"name": "trello_boards_verify", "url": relayURL, "tool": boards, "vendor_tool": boards, "mode": "verify",
		"audience": relayURL, "idempotency_argument": "idempotency_key", "app": "trello", "read_only": true})
	connect(ownerKey, map[string]any{"name": "trello_boards_direct", "url": "http://" + direct + "/", "tool": boards, "app": "trello", "read_only": true})
	// Coach's Card for a read: each tool granted, a count, nothing opened.
	card := map[string]any{"id": "card-leads", "subject": "agt_leads", "domain": "gateway",
		"grants":     []map[string]any{{"action": "trello_list_boards"}, {"action": "trello_me"}, {"action": "trello_boards_verify"}, {"action": "trello_boards_direct"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		if !strings.HasSuffix(name, "_direct") {
			args["idempotency_key"] = fmt.Sprintf("op-leads-%d", op)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		if res == nil {
			return false, string(raw)
		}
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff["sent"] == "yes", string(raw)
	}
	received := func(addr string) int {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var calls struct{ Received, Calls int }
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		return calls.Received + calls.Calls
	}

	// Closed: the sealed list (no app, so no row) and the member's profile
	// read (no row: its noun raises it).
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"trello_boards_direct", map[string]any{"idMember": "me"}},
		{"trello_me", map[string]any{}},
	} {
		if ok, text := callTool(c.name, c.args); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s should be closed: %v %s", c.name, ok, text)
		}
	}
	// A call that sends an argument the input doesn't name is no reviewed
	// read: classed as without the row, so it's closed.
	if ok, text := callTool("trello_list_boards", map[string]any{"idMember": "me", "callbackURL": "https://hooks.example"}); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("an unnamed argument sent to the board list: %v %s", ok, text)
	}
	if received(direct) != 0 || received(grant) != 0 || received(relay) != 0 {
		t.Fatal("a closed call reached its tool")
	}

	// The board list is a read on planque's grant (permit mode): it reaches
	// its tool, as the owner's lead triage first asks.
	if ok, text := callTool("trello_list_boards", map[string]any{"idMember": "me", "filter": "open"}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the relayed board list: %v %s", ok, text)
	}
	if received(grant) != 1 {
		t.Fatalf("the relayed board list didn't reach its tool: %d", received(grant))
	}
	// And on a verified call to the relay.
	if ok, text := callTool("trello_boards_verify", map[string]any{"idMember": "me"}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the verified board list: %v %s", ok, text)
	}
	if received(relay) != 1 {
		t.Fatalf("the verified board list didn't reach its tool: %d", received(relay))
	}
	if received(direct) != 0 {
		t.Fatalf("the sealed board list reached its tool: %d", received(direct))
	}
}
