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

// A vendor's verbless read tool narrowed to one read operation (Stripe's
// stripe_api_read pinned to GetCustomers, read-only) is a read on the universal
// classes, through the gateway, permitGate and decide: a relay's call (permit
// mode) and a sealed one each reach their tool under a Card that grants them.
// The same tool with no pin, or pinned to a write, stays unknown and closed,
// and an agent can't set the pinned operation; the tool left unpinned is
// pinned in place by the key that registered it, and is a read from then on.
// Pinned to GetInvoices, whose answer carries each invoice's hosted page, it
// is STRIPE_LIST_INVOICES' class instead (a pinned twin): closed under a
// Card that opens only reads, and nothing is sent.
func TestAPinnedReadIsAReadAndAnUnpinnedOneStaysClosed(t *testing.T) {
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
	direct, relay := freeAddr(t), freeAddr(t)
	// Stripe's read tool, as its server lists it: read-only, the operation an argument.
	extra := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(extra, []byte(`[{"name":"stripe_api_read","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"parameters":{"type":"object"},"idempotency_key":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", extra)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", extra)
	relayURL := "http://" + relay + "/v1/relay"

	// The account is on the universal classes since before now.
	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL,
		universal, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_pin", "roles": []string{"gateway_agent"}})

	pin := func(op string) json.RawMessage {
		if op == "" {
			return nil
		}
		return json.RawMessage(`{"stripe_api_operation_id":"` + op + `"}`)
	}
	// The relay's tools, as a vendor sign-in registers them: the Card's name,
	// Stripe's own vendor tool, read-only.
	relayTools := []struct{ name, vendor, op string }{
		{"list_customers", "stripe_api_read", "GetCustomers"},
		{"read_unpinned", "stripe_api_read", ""},
		{"read_pinned_write", "stripe_api_read", "PostCustomers"},
		{"list_invoices", "stripe_api_read", "GetInvoices"},
	}
	for _, rt := range relayTools {
		body := map[string]any{"name": rt.name, "url": relayURL, "tool": rt.vendor, "vendor_tool": rt.vendor, "mode": "verify", "audience": relayURL,
			"idempotency_argument": "idempotency_key", "app": "stripe", "read_only": true}
		if p := pin(rt.op); p != nil {
			body["fixed_arguments"] = p
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", rt.name, code, out)
		}
	}
	// A sealed connection of the same tool, pinned and not.
	for name, op := range map[string]string{"customers_direct": "GetCustomers", "unpinned_direct": ""} {
		body := map[string]any{"name": name, "url": "http://" + direct + "/", "tool": "stripe_api_read", "app": "stripe", "read_only": true}
		if p := pin(op); p != nil {
			body["fixed_arguments"] = p
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	card := map[string]any{"id": "card-pin", "subject": "agt_pin", "domain": "gateway",
		"grants": []map[string]any{{"action": "list_customers"}, {"action": "read_unpinned"}, {"action": "read_pinned_write"},
			{"action": "customers_direct"}, {"action": "unpinned_direct"}, {"action": "list_invoices"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		if !strings.HasSuffix(name, "_direct") {
			args["idempotency_key"] = fmt.Sprintf("op-pin-%d", op)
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
		// Sent: KIFF let it through and the gateway sent it (testtool answers a
		// tool from -tools as unknown; what's tested is KIFF's decision).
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

	// Closed first: the unpinned read, and the read pinned to a write, sealed and relayed. Nothing is sent.
	for _, name := range []string{"read_unpinned", "read_pinned_write", "unpinned_direct", "list_invoices"} {
		if ok, text := callTool(name, map[string]any{"parameters": map[string]any{"limit": 3}}); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s should stay closed: %v %s", name, ok, text)
		}
	}
	// An agent can't set the pinned operation, even to the pinned value.
	if ok, text := callTool("list_customers", map[string]any{"stripe_api_operation_id": "PostRefunds", "parameters": map[string]any{}}); ok || !strings.Contains(text, "stripe_api_operation_id is set by KIFF") {
		t.Fatalf("an agent set the pinned operation: %v %s", ok, text)
	}
	if received(direct) != 0 || received(relay) != 0 {
		t.Fatal("a closed or refused call reached its tool")
	}

	// The pinned reads are reads: each reaches its tool, sealed and relayed, never closed.
	if ok, text := callTool("customers_direct", map[string]any{"parameters": map[string]any{"limit": 3}}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the sealed pinned read: %v %s", ok, text)
	}
	if received(direct) != 1 {
		t.Fatalf("the sealed pinned read didn't reach its tool: %d", received(direct))
	}
	if ok, text := callTool("list_customers", map[string]any{"parameters": map[string]any{"limit": 3}}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the relayed pinned read: %v %s", ok, text)
	}
	if received(relay) != 1 {
		t.Fatalf("the relayed pinned read didn't reach its tool: %d", received(relay))
	}

	// The unpinned tool, registered before its relay pinned it, is pinned in
	// place by the key that registered it (PATCH, fixed_arguments): add-only,
	// and from then on it's a read, under the Card that already grants it.
	patch := func(key string, fixed string) (int, map[string]any) {
		return call(t, http.MethodPatch, gw+"/v1/connections/read_unpinned", key, map[string]any{"app": "stripe", "destructive_hint": false,
			"vendor_pins": []any{}, "fixed_arguments": json.RawMessage(fixed)})
	}
	if code, out := patch(ownerKey, `{"stripe_api_operation_id":"GetCustomers"}`); code != http.StatusForbidden {
		t.Fatalf("another key pinned the relay's tool: %d %v", code, out)
	}
	if code, out := patch(connector, `{"parameters":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("a pin on an argument that isn't a string: %d %v", code, out)
	}
	if code, out := patch(connector, `{"stripe_api_operation_id":"GetCustomers"}`); code != http.StatusNoContent {
		t.Fatalf("the relay's pin: %d %v", code, out)
	}
	// The change is kept beside the tool with the class it moved: from closed (unknown, so irreversible) to read.
	var moved string
	if err := pool.QueryRow(ctx, `SELECT (old->>'class') || ' -> ' || (new->>'class') FROM gateway.tool_patches WHERE tenant_id = $1 AND name = 'read_unpinned'`, tenantID).Scan(&moved); err != nil ||
		moved != "irreversible -> read" {
		t.Fatalf("the recorded class move: %q %v", moved, err)
	}
	if code, out := patch(connector, `{"stripe_api_operation_id":"PostCustomers"}`); code != http.StatusConflict {
		t.Fatalf("a pin changed after: %d %v", code, out)
	}
	if code, out := patch(connector, `{}`); code != http.StatusConflict {
		t.Fatalf("a pin taken away: %d %v", code, out)
	}
	if ok, text := callTool("read_unpinned", map[string]any{"stripe_api_operation_id": "PostCustomers", "parameters": map[string]any{}}); ok || !strings.Contains(text, "stripe_api_operation_id is set by KIFF") {
		t.Fatalf("an agent set the operation pinned in place: %v %s", ok, text)
	}
	if received(relay) != 1 {
		t.Fatal("a refused call reached its tool")
	}
	if ok, text := callTool("read_unpinned", map[string]any{"parameters": map[string]any{"limit": 3}}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the read pinned in place: %v %s", ok, text)
	}
	if received(relay) != 2 {
		t.Fatalf("the read pinned in place didn't reach its tool: %d", received(relay))
	}
}
