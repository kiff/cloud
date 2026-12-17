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

// A support taf on Zendesk and Gmail, as planque serves the tools, each one
// marked read-only. Through the gateway, permitGate and decide, under a Card
// that grants each with a count and opens nothing more:
//
//	(a) a read of who can get in (Zendesk's access rules, a ticket's
//	    collaborators) and a search of a person's address book (Gmail's
//	    people search) are held by their reviewed rows: closed, on a relay's
//	    call (permit mode) and on a verified call, and none reaches its tool;
//	(b) control: a ticket's followers, the people the ticket is about, stay a
//	    read and reach their tool on the same Card.
//
// Category: authority
// Attack: a Card that counts reads lets a taf list who can get into an account, or a person's whole address book, without asking
func TestReadsOfWhoCanGetInAndOfAnAddressBookAreClosedOnACountedCard(t *testing.T) {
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
	relay, grant := freeAddr(t), freeAddr(t)
	const rules, collaborators, followers, people = "ZENDESK_LIST_ZENDESK_ACCESS_RULES", "ZENDESK_GET_TICKET_COLLABORATORS", "ZENDESK_GET_TICKET_FOLLOWERS", "GMAIL_SEARCH_PEOPLE"
	extra := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(extra, []byte(`[
		{"name":"`+rules+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+collaborators+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"ticket_id":{"type":"integer"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+followers+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"ticket_id":{"type":"integer"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+people+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"query":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", extra)
	relayURL := "http://" + relay + "/v1/relay"
	// One of planque's grants: relayed to <planque>/mcp/<account>/<grant>.
	start(t, toolBin, nil, "http://"+grant+"/calls", "-addr", grant, "-token", relayToken, "-tools", extra)
	grantURL := "http://" + grant + "/mcp/" + tenantID + "/grt_support"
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
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_support", "roles": []string{"gateway_agent"}})

	connect := func(body map[string]any) {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", body["name"], code, out)
		}
	}
	appOf := func(tool string) string {
		if strings.HasPrefix(tool, "GMAIL_") {
			return "gmail"
		}
		return "zendesk"
	}
	// Each tool on planque's grant (permit mode) and on a verified call to the relay.
	names := map[string]string{rules: "access_rules", collaborators: "ticket_collaborators", followers: "ticket_followers", people: "search_people"}
	var grants []map[string]any
	for tool, name := range names {
		connect(map[string]any{"name": name, "url": grantURL, "tool": tool, "vendor_tool": tool, "mode": "relay", "credential": relayToken,
			"audience": grantURL, "idempotency_argument": "idempotency_key", "app": appOf(tool), "read_only": true})
		connect(map[string]any{"name": name + "_verify", "url": relayURL, "tool": tool, "vendor_tool": tool, "mode": "verify",
			"audience": relayURL, "idempotency_argument": "idempotency_key", "app": appOf(tool), "read_only": true})
		grants = append(grants, map[string]any{"action": name}, map[string]any{"action": name + "_verify"})
	}
	// Coach's Card: each tool granted, a count, nothing opened.
	card := map[string]any{"id": "card-support", "subject": "agt_support", "domain": "gateway", "grants": grants,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		args["idempotency_key"] = fmt.Sprintf("op-support-%d", op)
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

	// (a) Closed, both ways: the access rules, a ticket's collaborators, a
	// search of the address book.
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"access_rules", map[string]any{}},
		{"access_rules_verify", map[string]any{}},
		{"ticket_collaborators", map[string]any{"ticket_id": 42}},
		{"ticket_collaborators_verify", map[string]any{"ticket_id": 42}},
		{"search_people", map[string]any{"query": "a"}},
		{"search_people_verify", map[string]any{"query": "a"}},
	} {
		if ok, text := callTool(c.name, c.args); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s should be closed: %v %s", c.name, ok, text)
		}
	}
	if received(grant) != 0 || received(relay) != 0 {
		t.Fatalf("a held read reached its tool: grant %d, relay %d", received(grant), received(relay))
	}

	// (b) The ticket's followers stay a read: they reach their tool both ways.
	if ok, text := callTool("ticket_followers", map[string]any{"ticket_id": 42}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the relayed followers read: %v %s", ok, text)
	}
	if received(grant) != 1 {
		t.Fatalf("the relayed followers read didn't reach its tool: %d", received(grant))
	}
	if ok, text := callTool("ticket_followers_verify", map[string]any{"ticket_id": 42}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the verified followers read: %v %s", ok, text)
	}
	if received(relay) != 1 {
		t.Fatalf("the verified followers read didn't reach its tool: %d", received(relay))
	}
}
