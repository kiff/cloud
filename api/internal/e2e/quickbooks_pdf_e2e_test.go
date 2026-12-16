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

// QuickBooks' printable PDF reads (classes/quickbooks.json: hands_out link)
// ask their owner on every call, through the gateway, permitGate and decide,
// on an account on the universal classes. The app marks each read-only, and
// a Card opens irreversible on them and counts 50 calls a day:
//
//	(a) each of the five, through the relay (permit mode), and the invoice's
//	    PDF through a server the gateway verifies too, is held for its owner
//	    with KIFF's each-call ask on every call, and never reaches the tool;
//	(b) the payment and refund receipt PDFs (money by name, the same link),
//	    on a Card that opens money, as a refund job's does, are held the
//	    same way (a Card that only counts holds money on every call anyway:
//	    the link these hand out is in the gateway's own marks, which
//	    TestQuickBooksMoneyPDFDownloadsHandOutALink reads);
//	(c) control: on the same Card, the invoice's own record read
//	    (QUICKBOOKS_READ_INVOICE) reaches its tool within the count.
//
// Category: authority
// Attack: a Card that lets a taf read an invoice lets it fetch the invoice's PDF, staged behind a presigned link that opens with no sign-in, without asking
func TestQuickBooksPDFReadsAreHeldOnEveryCall(t *testing.T) {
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

	pdfs := []string{"QUICKBOOKS_GET_INVOICE_PDF", "QUICKBOOKS_GET_ESTIMATE_PDF", "QUICKBOOKS_GET_PURCHASE_ORDER_PDF",
		"QUICKBOOKS_GET_CREDIT_MEMO_PDF", "QUICKBOOKS_GET_SALESRECEIPT_PDF"}
	moneyPDFs := []string{"QUICKBOOKS_GET_PAYMENT_PDF", "QUICKBOOKS_GET_REFUND_RECEIPT_PDF"}
	const record = "QUICKBOOKS_READ_INVOICE"
	schema := `{"type":"object","properties":{"id":{"type":"string"},"op":{"type":"string"}}}`
	var listed []string
	for _, name := range append(append(append([]string{}, pdfs...), moneyPDFs...), record) {
		listed = append(listed, `{"name":"`+name+`","inputSchema":`+schema+`,"readOnlyHint":true}`)
	}
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte("["+strings.Join(listed, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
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

	type conn struct{ name, tool, mode, url string }
	money := map[string]bool{}
	conns := []conn{{"qb_invoice_pdf_verify", "QUICKBOOKS_GET_INVOICE_PDF", "verify", verifiedURL}, {"qb_record", record, "relay", relayURL}}
	for _, p := range pdfs {
		conns = append(conns, conn{"qb_" + strings.ToLower(strings.TrimPrefix(p, "QUICKBOOKS_GET_")), p, "relay", relayURL})
	}
	for _, p := range moneyPDFs {
		name := "qb_" + strings.ToLower(strings.TrimPrefix(p, "QUICKBOOKS_GET_"))
		conns = append(conns, conn{name, p, "relay", relayURL})
		money[name] = true
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	var grants []map[string]any
	for _, c := range conns {
		body := map[string]any{"name": c.name, "url": c.url, "tool": c.tool, "vendor_tool": c.tool, "mode": c.mode, "audience": c.url,
			"idempotency_argument": "op", "app": "quickbooks"}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.name, code, out)
		}
		opens := irreversible
		if money[c.name] {
			opens = []map[string]any{{"class": "money"}}
		}
		grants = append(grants, map[string]any{"action": c.name, "opens": opens})
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-qb-count", "subject": "agt_qb", "domain": "gateway",
		"grants": grants, "aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	n := 0
	try := func(tool string) (map[string]any, string, bool) {
		t.Helper()
		n++
		before := reachedAt(t, relay) + reachedAt(t, verified)
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"id": "130", "op": fmt.Sprintf("op-qb-%d", n)}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw), reachedAt(t, relay)+reachedAt(t, verified) > before
	}

	// (a) and (b) Each PDF read, both ways for the invoice's, and the two money ones on a Card that opens money: held on
	// every call, never sent.
	for _, c := range conns {
		if c.tool == record {
			continue
		}
		for range 2 {
			kiff, raw, reached := try(c.name)
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, "every call of this tool waits for approval") {
				t.Errorf("(a) %s, on a Card that opens it and counts: not held with the each-call ask: %s", c.name, raw)
			}
		}
	}
	// (c) The control: the invoice's record read runs inside the same Card's count.
	if kiff, raw, reached := try("qb_record"); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
		t.Errorf("(c) the invoice's record read on the same Card: not sent within its count: %s", raw)
	}
}
