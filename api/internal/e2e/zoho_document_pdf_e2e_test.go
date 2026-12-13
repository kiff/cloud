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

// A Zoho document read held by its arguments (classes/zoho-invoice.json,
// hands_out_when accept "pdf" and print) asks its owner on every call that
// asks for the PDF, through the gateway, permitGate and decide, on an account
// on the universal classes. The app marks ZOHO_INVOICE_GET_INVOICE read-only,
// and a Card opens irreversible on it and counts 50 calls a day:
//
//	(a) through the relay (permit mode) and through a server the gateway
//	    verifies, a call with accept "pdf", or with print true, is held for
//	    its owner with KIFF's each-call ask, and never reaches the tool;
//	(b) control: on the same Card and connections, accept "json" reads the
//	    invoice's record and reaches it within the count.
//
// Category: authority
// Attack: a Card that lets a taf read an invoice lets it fetch the invoice as a PDF, handed out as a no-sign-in link, without asking
func TestAZohoDocumentReadAskedAsAPDFIsHeldOnEveryCall(t *testing.T) {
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

	const invoice = "ZOHO_INVOICE_GET_INVOICE"
	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"invoice_id":{"type":"string"},"accept":{"type":"string"},"print":{"type":"boolean"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"`+invoice+`","inputSchema":`+schema+`,"readOnlyHint":true}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, verified := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+verified+"/calls", "-addr", verified, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_zi"
	verifiedURL := "http://" + verified + "/mcp/" + tenantID + "/grt_zi"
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
	agent := key(map[string]any{"label": "agent", "agent_id": "agt_zi", "roles": []string{"gateway_agent"}})

	for _, c := range []struct{ name, mode, url string }{{"zi_invoice_relay", "relay", relayURL}, {"zi_invoice_verify", "verify", verifiedURL}} {
		body := map[string]any{"name": c.name, "url": c.url, "tool": invoice, "vendor_tool": invoice, "mode": c.mode, "audience": c.url,
			"idempotency_argument": "op", "app": "zoho-invoice"}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.name, code, out)
		}
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-zi-count", "subject": "agt_zi", "domain": "gateway",
		"grants":     []map[string]any{{"action": "zi_invoice_relay", "opens": irreversible}, {"action": "zi_invoice_verify", "opens": irreversible}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	n := 0
	try := func(tool string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		n++
		args["op"] = fmt.Sprintf("op-zi-%d", n)
		before := reachedAt(t, relay) + reachedAt(t, verified)
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw), reachedAt(t, relay)+reachedAt(t, verified) > before
	}

	// (a) The invoice asked for as a PDF, or printed: held on every call, both ways, never sent.
	for _, tool := range []string{"zi_invoice_relay", "zi_invoice_verify"} {
		for _, args := range []map[string]any{{"invoice_id": "INV-1", "accept": "pdf"}, {"invoice_id": "INV-1", "print": true}, {"invoice_id": "INV-1", "accept": "pdf"}} {
			kiff, raw, reached := try(tool, args)
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "every call of this tool waits for approval") {
				t.Errorf("(a) %s with %v, on a Card that opens it and counts: not held with the each-call ask: %s", tool, args, raw)
			}
		}
	}
	// (b) The control: the same read asking for the record runs inside the same Card's count, both ways.
	for _, tool := range []string{"zi_invoice_relay", "zi_invoice_verify"} {
		if kiff, raw, reached := try(tool, map[string]any{"invoice_id": "INV-1", "accept": "json"}); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
			t.Errorf("(b) %s with accept json on the same Card: not sent within its count: %s", tool, raw)
		}
	}
}
