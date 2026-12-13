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

// A reviewed tool that hands out a bearer link (classes/quickbooks.json,
// hands_out "link") asks its owner on every call, through the gateway,
// permitGate and decide, on an account on the universal classes. A Card
// opens irreversible on it and counts 50 calls a day:
//
//	(a) through the relay (permit mode) and through a server the gateway
//	    verifies, QUICKBOOKS_QUERY_INVOICES is held for its owner on every
//	    call, with KIFF's each-call ask, and never reaches the tool;
//	(b) control: on the same Card, QUICKBOOKS_CREATE_ESTIMATE, reviewed
//	    irreversible and unmarked, runs within the count and reaches it.
//
// Category: authority
// Attack: a Card that opens a free query and counts it lets a taf fetch every attachment's no-sign-in link without asking
func TestAReviewedToolThatHandsOutALinkIsHeldOnEveryCall(t *testing.T) {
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

	const query, estimate = "QUICKBOOKS_QUERY_INVOICES", "QUICKBOOKS_CREATE_ESTIMATE"
	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"query":{"type":"string"},"customer":{"type":"string"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"`+query+`","inputSchema":`+schema+`},{"name":"`+estimate+`","inputSchema":`+schema+`}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Two planques beside this KIFF: one the gateway calls with the relay's token (permit mode), one it calls
	// and verifies (verify mode).
	relay, verified := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+verified+"/calls", "-addr", verified, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_qb"
	verifiedURL := "http://" + verified + "/mcp/" + tenantID + "/grt_qb"
	planques := "KIFF_PLANQUE_URLS=" + relayURL + "," + verifiedURL

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques, universal, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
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
	agent := key(map[string]any{"label": "agent", "agent_id": "agt_qb", "roles": []string{"gateway_agent"}})

	// The relay's QuickBooks tools under their app, by their names at the app: the query through the relay and
	// through a server the gateway verifies, the estimate through the relay.
	for _, c := range []struct{ name, tool, mode, url string }{{"qb_query_relay", query, "relay", relayURL}, {"qb_query_verify", query, "verify", verifiedURL},
		{"qb_estimate", estimate, "relay", relayURL}} {
		body := map[string]any{"name": c.name, "url": c.url, "tool": c.tool, "vendor_tool": c.tool, "mode": c.mode, "audience": c.url,
			"idempotency_argument": "op", "app": "quickbooks"}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.name, code, out)
		}
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-qb-count", "subject": "agt_qb", "domain": "gateway",
		"grants": []map[string]any{{"action": "qb_query_relay", "opens": irreversible}, {"action": "qb_query_verify", "opens": irreversible},
			{"action": "qb_estimate", "opens": irreversible}},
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
		args["op"] = fmt.Sprintf("op-qb-%d", n)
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

	// (a) The free query, which can answer Attachable's TempDownloadUri: held on every call, both ways, never sent.
	for _, tool := range []string{"qb_query_relay", "qb_query_verify"} {
		for i := 0; i < 2; i++ {
			kiff, raw, reached := try(tool, map[string]any{"query": "select * from Attachable"})
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "every call of this tool waits for approval") {
				t.Errorf("(a) %s, call %d, on a Card that opens it and counts: not held with the each-call ask: %s", tool, i+1, raw)
			}
		}
	}
	// (b) The control: a reviewed irreversible row with no mark runs inside the same Card's count.
	if kiff, raw, reached := try("qb_estimate", map[string]any{"customer": "C-1"}); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
		t.Errorf("(b) the unmarked estimate on the same Card: not sent within its count: %s", raw)
	}
}

// reachedAt is how many calls the test tool at addr received.
func reachedAt(t *testing.T, addr string) int64 {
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
