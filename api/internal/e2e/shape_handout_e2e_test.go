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

// A read whose output schema hands out a link asks its owner on every call
// where its answer comes whole, and runs where planque leaves the link out,
// through the gateway, permitGate and decide, on an account on the universal
// classes (design/class-by-kind.md, rule 2). Both tools are listed read-only
// with a read verb and no reviewed row; only their output schemas differ. A
// Card counts 50 calls a day and opens irreversible:
//
//	(a) through a server the gateway verifies, ACME_GET_FILE, whose schema
//	    names download_url beside expires_at, is held for its owner on every
//	    call, with KIFF's each-call ask, and never reaches the tool. So is
//	    ACME_GET_KEY through the relay, whose schema names an api_key;
//	(b) through planque's relay, ACME_GET_FILE reaches the tool within the
//	    count, with no ask: its permit says it only looks, and planque leaves
//	    the link out of a look's answer;
//	(c) control: ACME_GET_NOTE, whose schema names nothing that lets anyone
//	    in, is a read and reaches the tool within the count;
//	(d) a step of an app whose calls let somebody in by one argument, closed
//	    to what it lists: through planque's relay its record says that none
//	    of its calls do, and one that asks for it all the same is refused
//	    before anything is decided, at its top or inside what it takes.
//	    Through a server whose calls the gateway doesn't check, its record
//	    says that some do, and that call is held.
//
// Category: authority
// Attack: a read-only get_ whose answer is a no-sign-in download link, or a key, runs as a plain read under a Card's count
// Refused: held on every call, but where the link never reaches the taf
func TestAReadWhoseOutputHandsOutALinkIsHeldOnEveryCall(t *testing.T) {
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

	const query, estimate, secret = "ACME_GET_FILE", "ACME_GET_NOTE", "ACME_GET_KEY"
	const step = "stripe_api_write"
	closed := `{"type":"object","properties":{"op":{"type":"string"},"id":{"type":"string"},"discounts":{"type":"array","items":{"type":"object","properties":{"coupon":{"type":"string"}}}}},"additionalProperties":false}`
	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"query":{"type":"string"},"customer":{"type":"string"},"op":{"type":"string"}}}`
	link := `{"type":"object","properties":{"download_url":{"type":"string"},"expires_at":{"type":"string"}}}`
	plain := `{"type":"object","properties":{"title":{"type":"string"},"body":{"type":"string"}}}`
	keyed := `{"type":"object","properties":{"api_key":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"`+step+`","inputSchema":`+closed+`},{"name":"`+secret+`","inputSchema":`+schema+`,"outputSchema":`+keyed+`,"readOnlyHint":true},{"name":"`+query+`","inputSchema":`+schema+`,"outputSchema":`+link+`,"readOnlyHint":true},{"name":"`+estimate+`","inputSchema":`+schema+`,"outputSchema":`+plain+`,"readOnlyHint":true}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Two planques beside this KIFF: one the gateway calls with the relay's token (permit mode), one it calls
	// and verifies (verify mode).
	relay, verified := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+verified+"/calls", "-addr", verified, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_acme"
	verifiedURL := "http://" + verified + "/mcp/" + tenantID + "/grt_acme"
	planques := "KIFF_PLANQUE_URLS=http://" + relay + ",http://" + verified // their addresses, as each service is started with

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", planques, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agent := key(map[string]any{"label": "agent", "agent_id": "agt_acme", "roles": []string{"gateway_agent"}})

	// The relay's QuickBooks tools under their app, by their names at the app: the query through the relay and
	// through a server the gateway verifies, the estimate through the relay.
	for _, c := range []struct{ name, tool, mode, url string }{{"acme_file_relay", query, "relay", relayURL}, {"acme_file_verify", query, "verify", verifiedURL},
		{"acme_note", estimate, "relay", relayURL}, {"acme_key", secret, "relay", relayURL}} {
		body := map[string]any{"name": c.name, "url": c.url, "tool": c.tool, "vendor_tool": c.tool, "mode": c.mode, "audience": c.url,
			"idempotency_argument": "op", "app": "acme", "read_only": true}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.name, code, out)
		}
	}
	for name, c := range map[string]struct{ mode, url, hands string }{"step_relay": {"relay", relayURL, "none"}, "step_verify": {"verify", verifiedURL, "some"}} {
		body := map[string]any{"name": name, "url": c.url, "tool": step, "vendor_tool": step, "mode": c.mode, "audience": c.url, "idempotency_argument": "op", "app": "stripe"}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
		var hands string
		if err := pool.QueryRow(ctx, `SELECT class_hands_out FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, tenantID, name).Scan(&hands); err != nil || hands != c.hands {
			t.Errorf("(d) %s is recorded as handing out on %q of its calls, want %q: %v", name, hands, c.hands, err)
		}
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-acme-count", "subject": "agt_acme", "domain": "gateway",
		"grants": []map[string]any{{"action": "acme_file_relay", "opens": irreversible}, {"action": "acme_file_verify", "opens": irreversible},
			{"action": "acme_key", "opens": irreversible}, {"action": "acme_note"},
			{"action": "step_relay", "opens": irreversible}, {"action": "step_verify", "opens": irreversible}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	calls := func() int64 {
		t.Helper()
		return reachedAt(t, relay) + reachedAt(t, verified)
	}
	n := 0
	try := func(tool string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		n++
		args["op"] = fmt.Sprintf("op-acme-%d", n)
		before := calls()
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw), calls() > before
	}

	// (a) The read whose answer comes whole with a download link, and the one that answers a key: held on every
	// call, never sent.
	for _, tool := range []string{"acme_file_verify", "acme_key"} {
		for i := 0; i < 2; i++ {
			kiff, raw, reached := try(tool, map[string]any{"query": "file-1"})
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "this read's answer holds a link or a key that opens without signing in, so it waits for approval each time") {
				t.Errorf("(a) %s, call %d, on a Card that opens it and counts: not held with the each-call ask: %s", tool, i+1, raw)
			}
		}
	}
	// (b) The same read on planque's grant: the link is left out of its answer, so it runs.
	for i := 0; i < 2; i++ {
		if kiff, raw, reached := try("acme_file_relay", map[string]any{"query": "file-1"}); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
			t.Errorf("(b) call %d, on planque's grant: not sent within its count: %s", i+1, raw)
		}
	}
	// (c) The control: the read whose answer names nothing that lets anyone in runs within the same Card's count.
	if kiff, raw, reached := try("acme_note", map[string]any{"customer": "C-1"}); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
		t.Errorf("(c) the plain read on the same Card: not sent within its count: %s", raw)
	}
	// (d) The step that lists no such argument: refused for it where its calls are checked, held where they aren't.
	for i, args := range []map[string]any{{"id": "sub_1", "expand": []string{"payload"}}, {"id": "sub_1", "discounts": []map[string]any{{"coupon": "c1", "expand": "payload"}}}} {
		args["op"] = fmt.Sprintf("op-step-%d", i)
		before := calls()
		_, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": 100 + i, "method": "tools/call", "params": map[string]any{"name": "step_relay", "arguments": args}})
		if e, _ := out["error"].(map[string]any); e == nil || e["code"] != float64(-32602) || calls() != before {
			t.Errorf("(d) a checked step that asks for a secret, %d: not refused for its shape: %v", i+1, out)
		}
	}
	if kiff, raw, reached := try("step_verify", map[string]any{"id": "sub_1", "expand": []string{"payload"}}); reached || kiff["state"] != "held" {
		t.Errorf("(d) the same step where nothing checks its calls: not held: %s", raw)
	}
}
