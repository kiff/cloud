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

// Stripe's read tool pinned to an operation KIFF's reviewed rows class as a
// read (GetRefunds) reaches its tool through the gateway, permitGate and
// decide on a relay's call (permit mode), under a Card that opens nothing.
// One charge, and the list of them, are each the same call as a named look of
// Stripe's on one of planque's grants, which takes each receipt link out of
// it: the list is a read, and one charge, which tells who paid, waits until
// the Card opens it by that. The same pinned read of a charge in verify mode on planque's
// host gets its answer whole, so it hands out a link and asks every call,
// and the list is money and closed on any other relay. The same tool on a
// sealed connection keeps no app (only a vendor relay's tool does), so no
// row reaches it: it stays money and closed. A call to the reviewed read that sends expand, by
// any spelling, or any argument its schema doesn't name, is refused before
// anything is decided. Nothing closed or refused reaches its tool.
func TestAReviewedReadIsAReadAndExpandClosesIt(t *testing.T) {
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
	// Stripe's read tool as planque narrows it: read-only, its input closed
	// to the operation KIFF pins, the charge and the idempotency key.
	extra := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(extra, []byte(`[{"name":"stripe_api_read","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"stripe_api_operation_id":{"type":"string"},"charge":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},`+
		// As Stripe lists it: its input doesn't say that it takes nothing else.
		`{"name":"stripe_api_details","readOnlyHint":true,"inputSchema":{"type":"object","required":["stripe_api_operation_id"],"properties":{"stripe_api_operation_id":{"type":"string"},"stripe_context":{"type":"string","x-mcp-header":"StripeContext"},"livemode":{"type":"boolean","x-mcp-header":"LiveMode"},"idempotency_key":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", extra)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", extra)
	relayURL := "http://" + relay + "/v1/relay"
	// One of planque's grants: relayed to <planque>/mcp/<account>/<grant>.
	start(t, toolBin, nil, "http://"+grant+"/calls", "-addr", grant, "-token", relayToken, "-tools", extra)
	grantURL := "http://" + grant + "/mcp/" + tenantID + "/grt_refunds"
	planques := "KIFF_PLANQUE_URLS=http://" + relay + ",http://" + grant

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques,
		"KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", planques, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_rows", "roles": []string{"gateway_agent"}})

	pin := func(op string) json.RawMessage {
		return json.RawMessage(`{"stripe_api_operation_id":"` + op + `"}`)
	}
	for name, op := range map[string]string{"list_refunds": "GetRefunds", "charge_off_grant": "GetChargesCharge", "list_charges": "GetCharges"} {
		url := relayURL
		if name == "charge_off_grant" {
			// A grant's address on planque's host, but in verify mode: no grant of planque's.
			url = "http://" + relay + "/mcp/" + tenantID + "/grt_refunds"
		}
		body := map[string]any{"name": name, "url": url, "tool": "stripe_api_read", "vendor_tool": "stripe_api_read", "mode": "verify", "audience": url,
			"idempotency_argument": "idempotency_key", "app": "stripe", "read_only": true, "fixed_arguments": pin(op)}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	for name, op := range map[string]string{"read_charge": "GetChargesCharge", "charge_before": "GetChargesCharge", "list_on_grant": "GetCharges"} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": grantURL, "tool": "stripe_api_read",
			"vendor_tool": "stripe_api_read", "mode": "relay", "credential": relayToken, "audience": grantURL, "idempotency_argument": "idempotency_key",
			"app": "stripe", "read_only": true, "fixed_arguments": pin(op)}); code != http.StatusCreated {
			t.Fatalf("connect %s on planque's grant: %d %v", name, code, out)
		}
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "details", "url": grantURL, "tool": "stripe_api_details",
		"vendor_tool": "stripe_api_details", "mode": "relay", "credential": relayToken, "audience": grantURL, "idempotency_argument": "idempotency_key",
		"app": "stripe", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect details on planque's grant: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "refunds_direct", "url": "http://" + direct + "/",
		"tool": "stripe_api_read", "app": "stripe", "read_only": true, "fixed_arguments": pin("GetRefunds")}); code != http.StatusCreated {
		t.Fatalf("connect refunds_direct: %d %v", code, out)
	}
	card := map[string]any{"id": "card-rows", "subject": "agt_rows", "domain": "gateway",
		"grants":     []map[string]any{{"action": "list_refunds"}, {"action": "charge_before"}, {"action": "read_charge", "opens": []map[string]any{{"class": "irreversible", "argument": "about", "value": "payer"}}}, {"action": "list_on_grant"}, {"action": "details"}, {"action": "list_charges"}, {"action": "charge_off_grant", "opens": []map[string]any{{"class": "money"}}}, {"action": "refunds_direct"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		if !strings.HasSuffix(name, "_direct") && name != "details" {
			args["idempotency_key"] = fmt.Sprintf("op-rows-%d", op)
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

	// Closed: the charges list off planque's grant (money) and the sealed
	// GetRefunds (no app).
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"list_charges", map[string]any{"charge": "ch_1"}},
		{"refunds_direct", map[string]any{"charge": "ch_1"}},
	} {
		if ok, text := callTool(c.name, c.args); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s %v should be closed: %v %s", c.name, c.args, ok, text)
		}
	}
	// An argument its schema doesn't name, expand in any spelling included, is
	// refused outright: a pinned tool takes only those it lists.
	for _, k := range []string{"expand", "expand[]", "Expand[0]", "expand%5B%5D", "include"} {
		// On planque's grant by the tool's schema, which is checked first.
		for name, why := range map[string]string{"list_refunds": "isn't an argument of this tool", "list_on_grant": "arguments has " + k + ", which it doesn't take"} {
			if ok, text := callTool(name, map[string]any{"charge": "ch_1", k: []any{"charge"}}); ok || !strings.Contains(text, why) {
				t.Fatalf("%s sent to %s: %v %s", k, name, ok, text)
			}
		}
	}
	// The pinned operation sent by another spelling is refused outright.
	for _, k := range []string{"Stripe_Api_Operation_Id", "stripe_api_operation_id[]", "stripe_api_operation_id%255B%255D", "+Stripe_Api_Operation_Id+"} {
		if ok, text := callTool("list_refunds", map[string]any{"charge": "ch_1", k: "GetChargesCharge"}); ok || !strings.Contains(text, "which KIFF sets for this tool") {
			t.Fatalf("%s sent beside the pin: %v %s", k, ok, text)
		}
	}
	// The charge read off planque's grants gets its answer whole, receipt link included: on a Card that opens its
	// money, it's held for the owner on every call, and doesn't reach its tool.
	for range 2 {
		if ok, text := callTool("charge_off_grant", map[string]any{"charge": "ch_1"}); ok || !strings.Contains(text, `"state":"held"`) {
			t.Fatalf("the charge read off planque's grant should ask each call: %v %s", ok, text)
		}
	}
	// On planque's grant it tells who paid, so a Card that doesn't open that asks too.
	if ok, text := callTool("charge_before", map[string]any{"charge": "ch_1"}); ok || !strings.Contains(text, `"state":"held"`) {
		t.Fatalf("one payment read on a Card that says nothing of who paid: %v %s", ok, text)
	}
	if received(direct) != 0 || received(relay) != 0 || received(grant) != 0 {
		t.Fatal("a closed, refused or asked call reached its tool")
	}

	// The reviewed reads are reads: the refunds list on the relay, the charge read and the charges list on planque's
	// grant. Each reaches its tool.
	for _, r := range []struct{ name, addr string }{{"list_refunds", relay}, {"read_charge", grant}, {"list_on_grant", grant}} {
		before := received(r.addr)
		if ok, text := callTool(r.name, map[string]any{"charge": "ch_1"}); !ok || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("the reviewed read %s: %v %s", r.name, ok, text)
		}
		if received(r.addr) != before+1 {
			t.Fatalf("the reviewed read %s didn't reach its tool: %d", r.name, received(r.addr))
		}
	}
	if received(direct) != 0 {
		t.Fatalf("the sealed GetRefunds reached its tool: %d", received(direct))
	}

	// Stripe's describing tool, as it's registered: a look at an operation's fields reaches it, and one that sends more is closed.
	look := func(more map[string]any) (bool, string) {
		args := map[string]any{"stripe_api_operation_id": "PostRefunds", "livemode": false}
		for k, v := range more {
			args[k] = v
		}
		return callTool("details", args)
	}
	if ok, text := look(nil); !ok || received(grant) != 3 {
		t.Fatalf("a look at an operation's fields: %v, %d received: %s", ok, received(grant), text)
	}
	for _, more := range []map[string]any{{"expand": []any{"charge"}}, {"Livemode": true}, {"idempotency_key": "op_theirs"}} {
		if ok, text := look(more); ok {
			t.Fatalf("a look that sends %v went: %s", more, text)
		}
	}
	if received(grant) != 3 {
		t.Fatalf("a look that sends more reached its tool: %d", received(grant))
	}
}
