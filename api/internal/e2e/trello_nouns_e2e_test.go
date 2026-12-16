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

// The owner's lead-triage taf on Trello, as planque serves it under the
// taf's own names: the board list and a list's cards are reads, and adding a
// card is a write, by Trello's reviewed noun rows ("card" is a card on a
// board, "member" the account a board hangs from). Through the gateway,
// permitGate and decide, under a Card that grants each with a count and
// opens nothing, they reach their tools on a relay's call (permit mode, on
// one of planque's grants) and on a verified call to the relay. On a sealed
// connection the same card add keeps no app, so no noun row reaches it: it's
// money and closed. A read of a member's tokens keeps its raise: closed.
// Nothing closed reaches its tool.
func TestTrellosCardsAndBoardsRunOnACountedCard(t *testing.T) {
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
	// Trello's tools as planque registers them, each input closed
	// (additionalProperties false): three read-only, the card add not.
	const boards, cards, add, tokens = "TRELLO_GET_MEMBERS_BOARDS_BY_ID_MEMBER", "TRELLO_GET_LISTS_CARDS_BY_ID_LIST", "TRELLO_ADD_CARDS", "TRELLO_GET_MEMBERS_TOKENS_BY_ID_MEMBER"
	extra := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(extra, []byte(`[
		{"name":"`+boards+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"idMember":{"type":"string"},"filter":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+cards+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"idList":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+add+`","inputSchema":{"type":"object","properties":{"idList":{"type":"string"},"name":{"type":"string"},"desc":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}},
		{"name":"`+tokens+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"idMember":{"type":"string"},"idempotency_key":{"type":"string"}},"additionalProperties":false}}]`), 0o600); err != nil {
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
	relayed := func(name, tool string, readOnly bool) {
		connect(connector, map[string]any{"name": name, "url": grantURL, "tool": tool, "vendor_tool": tool, "mode": "relay", "credential": relayToken,
			"audience": grantURL, "idempotency_argument": "idempotency_key", "app": "trello", "read_only": readOnly})
	}
	relayed("trello_list_boards", boards, true)
	relayed("trello_list_cards", cards, true)
	relayed("trello_add_card", add, false)
	relayed("trello_tokens", tokens, true)
	connect(connector, map[string]any{"name": "trello_add_card_verify", "url": relayURL, "tool": add, "vendor_tool": add, "mode": "verify",
		"audience": relayURL, "idempotency_argument": "idempotency_key", "app": "trello"})
	connect(ownerKey, map[string]any{"name": "trello_add_card_direct", "url": "http://" + direct + "/", "tool": add, "app": "trello"})
	connect(ownerKey, map[string]any{"name": "trello_cards_direct", "url": "http://" + direct + "/", "tool": cards, "app": "trello", "read_only": true})
	// Coach's Card: each tool granted, a count, nothing opened.
	var grants []map[string]any
	for _, a := range []string{"trello_list_boards", "trello_list_cards", "trello_add_card", "trello_tokens", "trello_add_card_verify", "trello_add_card_direct", "trello_cards_direct"} {
		grants = append(grants, map[string]any{"action": a})
	}
	card := map[string]any{"id": "card-leads", "subject": "agt_leads", "domain": "gateway", "grants": grants,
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

	// Closed: the sealed card add and card list (no app, so no noun row),
	// and the member's tokens read (a credential word keeps its raise).
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"trello_add_card_direct", map[string]any{"idList": "l1", "name": "Lead: Acme"}},
		{"trello_cards_direct", map[string]any{"idList": "l1"}},
		{"trello_tokens", map[string]any{"idMember": "me"}},
	} {
		if ok, text := callTool(c.name, c.args); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s should be closed: %v %s", c.name, ok, text)
		}
	}
	if received(direct) != 0 || received(grant) != 0 || received(relay) != 0 {
		t.Fatal("a closed call reached its tool")
	}

	// On planque's grant (permit mode) the board list, a list's cards and
	// the card add each reach their tool, as the owner's lead triage runs.
	for i, c := range []struct {
		name string
		args map[string]any
	}{
		{"trello_list_boards", map[string]any{"idMember": "me", "filter": "open"}},
		{"trello_list_cards", map[string]any{"idList": "l1"}},
		{"trello_add_card", map[string]any{"idList": "l1", "name": "Lead: Acme", "desc": "From the Contact us form"}},
	} {
		if ok, text := callTool(c.name, c.args); !ok || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("the relayed %s: %v %s", c.name, ok, text)
		}
		if got := received(grant); got != i+1 {
			t.Fatalf("the relayed %s didn't reach its tool: %d", c.name, got)
		}
	}
	// And the card add on a verified call to the relay.
	if ok, text := callTool("trello_add_card_verify", map[string]any{"idList": "l1", "name": "Lead: Acme"}); !ok || strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("the verified card add: %v %s", ok, text)
	}
	if received(relay) != 1 {
		t.Fatalf("the verified card add didn't reach its tool: %d", received(relay))
	}
	if received(direct) != 0 {
		t.Fatalf("a sealed call reached its tool: %d", received(direct))
	}
}
