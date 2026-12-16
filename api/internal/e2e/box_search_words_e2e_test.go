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

// A search through a site's own box, typed with the person's own words, is
// a write only on a person's run KIFF checked: the agents runtime marks the
// fill's ref "request" in the call's _meta (dev.kiff/provenance), and the
// call carries the run grant KIFF signed for the person (KIFF-Run-Grant).
// Through the gateway → permitGate → decide, with that grant it goes on the
// Card's count and reaches planque's browse_act. The same call with a grant
// KIFF didn't sign is refused (run_grant); with none, the gateway doesn't
// count the mark, and with no mark or a records one, it is irreversible,
// which the Card leaves closed: none of them reaches the tool. (A grant
// KIFF can't check at all is refused at decide, run_grant_unchecked:
// TestAClassThePersonsWordsLoweredNeedsAGrantKIFFChecked.) Through a connection
// that isn't a relay, the gateway keeps no app for browse_act, so the step
// rule never applies: the same marked call is irreversible and refused,
// signed grant or not.
func TestABoxSearchWithThePersonsWordsIsAWriteOnlyOnACheckedRun(t *testing.T) {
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
		if err := os.WriteFile(f, []byte(`[{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	direct := freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", tools("browse_act"))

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
	// The agent is one of the account's, so the owner may ask for a run of it.
	if code, out := call(t, http.MethodPost, api+"/v1/me/agents", owner, map[string]any{"id": "agt_search"}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("add the agent: %d %v", code, out)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_search", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_direct", "url": "http://" + direct + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect browse_act on a server that isn't a relay: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-box-search", "subject": "agt_search", "domain": "gateway",
		"grants": []map[string]any{{"action": "act_relay"}, {"action": "act_direct"}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	code, out := call(t, http.MethodPost, api+"/v1/me/run-grants", owner, map[string]any{"agent": "agt_search"})
	grant, _ := out["grant"].(string)
	if code != http.StatusOK || grant == "" {
		t.Fatalf("the owner's run grant: %d %v", code, out)
	}
	// A grant KIFF didn't sign: the signed one with its signature changed.
	forged := grant[:len(grant)-4] + "AAAA"
	if forged == grant {
		forged = grant[:len(grant)-4] + "BBBB"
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
	// search types the person's words into the shop's box and presses Enter
	// on its GET form, marked as the runtime marks it.
	search := func(tool, op string, marks map[string]any, grant string) (map[string]any, string) {
		t.Helper()
		steps := []any{
			map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search", "submits": false},
			map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true,
				"form": map[string]any{"method": "get", "action": "https://shop.example/recherche"}},
		}
		params := map[string]any{"name": tool, "arguments": map[string]any{"url": "https://shop.example/", "steps": steps, "op": op}}
		if marks != nil {
			params["_meta"] = map[string]any{"dev.kiff/provenance": marks}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": params})
		req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+agentKey)
		req.Header.Set("Content-Type", "application/json")
		if grant != "" {
			req.Header.Set("KIFF-Run-Grant", grant)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		res, _ := got["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff, string(raw)
	}
	request := map[string]any{"f1": "request"}

	// Through planque's relay: a checked run's search is a write, and reaches the tool.
	before := calls(relay)
	if kiff, raw := search("act_relay", "op-words-signed", request, grant); kiff["sent"] == "no" || kiff["state"] == "held" || kiff["state"] == "refused" {
		t.Fatalf("a checked run's box search: %s", raw)
	}
	if after := calls(relay); after != before+1 {
		t.Fatalf("a checked run's box search: the tool saw %d calls, was %d", after, before)
	}
	for i, c := range []struct {
		name   string
		marks  map[string]any
		grant  string
		reason string
	}{
		{"a grant KIFF didn't sign", request, forged, "run_grant"},
		{"no grant", request, "", "mandate_category_closed"},
		{"no mark, on a checked run", nil, grant, "mandate_category_closed"},
		{"a value from the records, on a checked run", map[string]any{"f1": "records"}, grant, "mandate_category_closed"},
	} {
		before := calls(relay)
		kiff, raw := search("act_relay", fmt.Sprintf("op-words-%d", i), c.marks, c.grant)
		if kiff["sent"] != "no" || kiff["state"] != "refused" || !strings.Contains(raw, c.reason) {
			t.Errorf("through the relay, %s: not refused with %s: %s", c.name, c.reason, raw)
		}
		if after := calls(relay); after != before {
			t.Errorf("through the relay, %s reached the tool", c.name)
		}
	}
	// Not a relay: the marked search is irreversible, refused, with any grant.
	for i, g := range []string{grant, forged} {
		before := calls(direct)
		kiff, raw := search("act_direct", fmt.Sprintf("op-words-direct-%d", i), request, g)
		if kiff["sent"] != "no" || kiff["state"] != "refused" {
			t.Errorf("not a relay, grant %d: not refused: %s", i, raw)
		}
		if after := calls(direct); after != before {
			t.Errorf("not a relay, grant %d reached the server", i)
		}
	}
}
