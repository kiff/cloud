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

	"github.com/kiff/cloud/api/internal/testdb"
)

// A browser call that carries a value from the person's records asks its
// owner every call, whatever the Card opens or counts (data leaving asks
// every time). The Card here opens browse_act to run as
// irreversible within a count of 20 a day, on a relay and on a server the
// gateway verifies, and each case runs on both. Through the gateway → permitGate →
// decide: the job's own words in a site's box go ahead on a checked run
// through the relay, as before; a fill or a box search the runtime marked records is held for the
// owner every time, on a checked run or with no run, and never reaches the
// tool; the same fill with no mark still runs within the Card's count, as
// before. The Card's served gate for the tool is "asks" for the calls that
// carry data out (gate_why access) and the Card's own gate for the rest;
// off a relay KIFF can't know the tool's kind, so every call there asks, as
// on main, and a records fill is held all the same. The agent reads why a
// records call waits, and the owner's hold says a value from their records
// goes to a site. Stripe's named charge read, through the relay and declared
// read-only, is held every call for its receipt link, and its hold says it
// only reads, never that it moves money.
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
	// The relay serves browse_act and Stripe's named charge read.
	relayTools := filepath.Join(t.TempDir(), "relay-tools.json")
	if err := os.WriteFile(relayTools, []byte(`[{"name":"browse_act","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}},`+
		`{"name":"STRIPE_RETRIEVE_CHARGE","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"charge":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", relayTools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// The same tool on a server the gateway verifies, not a relay.
	direct := freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", tools("browse_act"))

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act", "vendor_tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "charge_read", "url": relayURL, "tool": "STRIPE_RETRIEVE_CHARGE",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "stripe", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the relay's charge read: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-charge", "subject": "agt_records", "domain": "gateway",
		"grants": []map[string]any{{"action": "charge_read", "opens": []map[string]any{{"class": "money"}}}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the charge read's Card: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_direct", "url": "http://" + direct + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect browse_act on a server that isn't a relay: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-records", "subject": "agt_records", "domain": "gateway",
		"grants": []map[string]any{{"action": "act_relay", "opens": []map[string]any{{"class": "irreversible"}}}, {"action": "act_direct", "opens": []map[string]any{{"class": "irreversible"}}}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	code, out := call(t, http.MethodPost, api+"/v1/me/run-grants", owner, map[string]any{"agent": "agt_records"})
	grant, _ := out["grant"].(string)
	if code != http.StatusOK || grant == "" {
		t.Fatalf("the owner's run grant: %d %v", code, out)
	}

	calls := func() int64 {
		t.Helper()
		var all int64
		for _, addr := range []string{relay, direct} {
			resp, err := http.Get("http://" + addr + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			var c struct{ Received, Calls int64 }
			_ = json.NewDecoder(resp.Body).Decode(&c)
			resp.Body.Close()
			all += c.Received + c.Calls
		}
		return all
	}
	n := 0
	act := func(tool string, steps []any, marks map[string]any, grant string) (map[string]any, string, bool) {
		t.Helper()
		n++
		params := map[string]any{"name": tool, "arguments": map[string]any{"url": "https://shop.example/", "steps": steps, "op": fmt.Sprintf("op-records-%d", n)}}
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

	// Whoever is asked reads what goes and to which site. Of a server that KIFF can't vouch for, it doesn't know what its arguments
	// mean, so there it says no more than that a value goes.
	says := map[string]string{"act_relay": `This sends "INV-2041" to shop.example, so check it`, "act_direct": "This sends a value from your records to a site"}

	// On a relay and on a server the gateway verifies, the same.
	for _, tool := range []string{"act_relay", "act_direct"} {
		// The job's own words in the site's box, on a checked run: through the
		// relay it goes ahead, as before; a server that isn't a relay can't
		// vouch for the mark, so there it is held, never sent.
		kiff, raw, reached := act(tool, search("hp 305xl"), map[string]any{"f1": "request"}, grant)
		if ahead := reached && kiff["sent"] != "no" && kiff["state"] != "held" && kiff["state"] != "refused"; ahead != (tool == "act_relay") {
			t.Fatalf("%s: a checked run's box search with the job's words: %s", tool, raw)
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
			kiff, raw, reached := act(tool, c.steps, records, c.grant)
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" {
				t.Errorf("%s: %s, on a Card that opens it within a count: not held: %s", tool, c.name, raw)
			}
			// The agent reads why, never "every call of this tool"; the
			// owner's hold says which value goes, and to which site.
			if why, _ := kiff["why"].(string); !strings.Contains(why, "a value from the person's records") {
				t.Errorf("%s: %s: the agent reads %q", tool, c.name, why)
			}
			if id, _ := kiff["exception_id"].(string); id != "" {
				code, hold := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+id, owner, nil)
				if r, _ := hold["reason_text"].(string); code != http.StatusOK || !strings.HasPrefix(r, says[tool]) {
					t.Errorf("%s: %s: the owner's hold reads %d %q", tool, c.name, code, r)
				}
			}
		}
		// The same fill with no mark: through the relay the Card's count
		// answers it, as before; off a relay KIFF can't know the tool's kind,
		// so every call asks there, as on main.
		kiff, raw, reached = act(tool, fill, nil, grant)
		if ran := reached && kiff["state"] != "held" && kiff["sent"] != "no"; ran != (tool == "act_relay") {
			t.Errorf("%s: an unmarked fill on a Card that opens it within a count: %s", tool, raw)
		}
	}

	// Stripe's named charge read: held every call, and the owner reads that it
	// only reads but its answer holds a link, never that it moves money.
	n++
	before := calls()
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call", "params": map[string]any{"name": "charge_read",
		"arguments": map[string]any{"charge": "ch_1", "op": fmt.Sprintf("op-records-%d", n)}}})
	req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+agentKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	res, _ := got["result"].(map[string]any)
	meta, _ := res["_meta"].(map[string]any)
	kiff, _ := meta["dev.kiff/call"].(map[string]any)
	if kiff["state"] != "held" || calls() != before {
		t.Fatalf("Stripe's charge read: not held: %s", raw)
	}
	if why, _ := kiff["why"].(string); !strings.Contains(why, "holds a link or a key that opens without signing in") {
		t.Errorf("Stripe's charge read: the agent reads %q", why)
	}
	id, _ := kiff["exception_id"].(string)
	code, hold := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+id, owner, nil)
	if r, _ := hold["reason_text"].(string); code != http.StatusOK || !strings.HasPrefix(r, "This only reads, but its answer holds a link or a key") || strings.Contains(r, "moves money") {
		t.Errorf("Stripe's charge read: the owner's hold reads %d %q", code, r)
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
	for _, tool := range []string{"act_relay", "act_direct"} {
		var g map[string]any
		for _, x := range grants {
			if m, _ := x.(map[string]any); m["action"] == tool {
				g = m
			}
		}
		relayGate := g != nil && g["gate"] == "asks" && g["gate_why"] == "access" && g["gate_else"] == "limits"
		directGate := g != nil && g["gate"] == "asks" && g["kind_unknown"] == true
		if (tool == "act_relay" && !relayGate) || (tool == "act_direct" && !directGate) {
			t.Errorf("the Card's served gate for %s: %v", tool, g)
		}
	}
}
