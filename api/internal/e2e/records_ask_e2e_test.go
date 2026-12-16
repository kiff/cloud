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

// A browser call that carries a value from the person's records asks its
// owner every call, whatever the Card opens or counts (data leaving asks
// every time). The Card here opens browse_act to run as
// irreversible within a count of 20 a day. Through the gateway → permitGate →
// decide: the job's own words in a site's box go ahead on a checked run, as
// before; a fill or a box search the runtime marked records is held for the
// owner every time, on a checked run or with no run, and never reaches the
// tool; the same fill with no mark still runs within the Card's count, as
// before. The Card's served gate for the tool is "asks" for the calls that
// carry data out (gate_why access) and the Card's own gate for the rest.
func TestACallCarryingARecordIsHeldEveryCallWhateverTheCardCounts(t *testing.T) {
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
	if code, out := call(t, http.MethodPost, api+"/v1/me/agents", owner, map[string]any{"id": "agt_records"}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("add the agent: %d %v", code, out)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_records", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-records", "subject": "agt_records", "domain": "gateway",
		"grants": []map[string]any{{"action": "act_relay", "opens": []map[string]any{{"class": "irreversible"}}}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	code, out := call(t, http.MethodPost, api+"/v1/me/run-grants", owner, map[string]any{"agent": "agt_records"})
	grant, _ := out["grant"].(string)
	if code != http.StatusOK || grant == "" {
		t.Fatalf("the owner's run grant: %d %v", code, out)
	}

	calls := func() int64 {
		t.Helper()
		resp, err := http.Get("http://" + relay + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Calls int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received + c.Calls
	}
	n := 0
	act := func(steps []any, marks map[string]any, grant string) (map[string]any, string, bool) {
		t.Helper()
		n++
		params := map[string]any{"name": "act_relay", "arguments": map[string]any{"url": "https://shop.example/", "steps": steps, "op": fmt.Sprintf("op-records-%d", n)}}
		if marks != nil {
			params["_meta"] = map[string]any{"dev.kiff/provenance": marks}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call", "params": params})
		req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+agentKey)
		req.Header.Set("Content-Type", "application/json")
		if grant != "" {
			req.Header.Set("KIFF-Run-Grant", grant)
		}
		before := calls()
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
		return kiff, string(raw), calls() > before
	}
	search := func(words string) []any {
		return []any{
			map[string]any{"fill": "f1", "value": words, "label": "Search", "submits": false},
			map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true,
				"form": map[string]any{"method": "get", "action": "https://shop.example/recherche"}},
		}
	}
	fill := []any{map[string]any{"fill": "f1", "value": "INV-2041", "label": "Order number", "submits": false}}
	records := map[string]any{"f1": "records"}

	// The job's own words in the site's box, on a checked run: goes ahead, as before.
	if kiff, raw, reached := act(search("hp 305xl"), map[string]any{"f1": "request"}, grant); !reached || kiff["sent"] == "no" || kiff["state"] == "held" || kiff["state"] == "refused" {
		t.Fatalf("a checked run's box search with the job's words: %s", raw)
	}
	// A value from the records: held every call, never sent, on a run or not.
	for _, c := range []struct {
		name  string
		steps []any
		grant string
	}{
		{"a records fill on a checked run", fill, grant},
		{"the same fill again", fill, grant},
		{"a box search typed from the records on a checked run", search("INV-2041"), grant},
		{"a records fill with no run", fill, ""},
	} {
		kiff, raw, reached := act(c.steps, records, c.grant)
		if reached || kiff["state"] != "held" || kiff["sent"] != "no" {
			t.Errorf("%s, on a Card that opens it within a count: not held: %s", c.name, raw)
		}
	}
	// The same fill with no mark: the Card's count answers it, as before.
	if kiff, raw, reached := act(fill, nil, grant); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
		t.Errorf("an unmarked fill on a Card that opens it within a count: %s", raw)
	}

	// The Card's served gate: asks for the calls that carry data out, the Card's own for the rest.
	code, list := call(t, http.MethodGet, api+"/v1/me/mandates", owner, nil)
	if code != http.StatusOK {
		t.Fatalf("read the Cards: %d %v", code, list)
	}
	var grants []any
	for _, x := range list["mandates"].([]any) {
		if m, _ := x.(map[string]any); m["id"] == "card-records" {
			grants, _ = m["grants"].([]any)
		}
	}
	var g map[string]any
	for _, x := range grants {
		if m, _ := x.(map[string]any); m["action"] == "act_relay" {
			g = m
		}
	}
	if g == nil || g["gate"] != "asks" || g["gate_why"] != "access" || g["gate_else"] != "limits" {
		t.Errorf("the Card's served gate for browse_act: %v", g)
	}
}
