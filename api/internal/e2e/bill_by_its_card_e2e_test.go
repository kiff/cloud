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

// What closes a bill, or can't be taken back, runs only by the Card that names it, through gateway → permitGate → decide. Under a
// Card for refunds, agreed before any of these could be connected, each of Stripe's acts on an invoice, a credit note or a credit
// grant reaches nothing, whether it's the vendor's one write tool fixed to the act or a tool of the act's own name. Once a Card
// opens finalising, that act asks its owner each time, as every act that KIFF classes by its verb alone, and goes on their yes. Voiding, writing
// off, paying or deleting the same invoice still reaches nothing.
func TestAnActOnABillRunsOnlyByTheCardThatNamesIt(t *testing.T) {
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

	// Each act as a connection makes it a tool: the vendor's one write tool, fixed to one operation.
	fixed := map[string]string{
		"finalize_invoice":  "PostInvoicesInvoiceFinalize",
		"finalize_collect":  "PostInvoicesInvoiceFinalize",
		"void_invoice":      "PostInvoicesInvoiceVoid",
		"pay_invoice":       "PostInvoicesInvoicePay",
		"write_off_invoice": "PostInvoicesInvoiceMarkUncollectible",
		"delete_invoice":    "DeleteInvoicesInvoice",
		"attach_payment":    "PostInvoicesInvoiceAttachPayment",
		"void_credit_note":  "PostCreditNotesIdVoid",
		"void_credit_grant": "PostBillingCreditGrantsIdVoid",
	}
	// And as a tool of its own name.
	named := []string{
		"STRIPE_POST_V1_INVOICES_SEND_VOID_AN_INVOICE", "STRIPE_VOID_INVOICE", "STRIPE_POST_INVOICES_INVOICE_VOID",
		"STRIPE_POST_V1_INVOICES_VOID_AN_INVOICE", "STRIPE_POST_V1_INVOICES_FINALIZE_VOID_AN_INVOICE", "STRIPE_DELETE_V1_INVOICES_VOID_AN_INVOICE",
		"STRIPE_VOID_CREDIT_NOTE", "STRIPE_POST_BILLING_CREDIT_GRANTS_VOID_CREDIT_GRANT", "STRIPE_DELETE_INVOICE", "STRIPE_FINALIZE_INVOICE",
		"STRIPE_PAY_INVOICE", "STRIPE_MARK_INVOICE_UNCOLLECTIBLE",
	}
	var served []string
	schema := `"inputSchema":{"type":"object","properties":{"invoice":{"type":"string"},"amount":{"type":"integer"},"auto_advance":{"type":"string"},"stripe_api_operation_id":{"type":"string"},"planque_op":{"type":"string"}},"additionalProperties":false}`
	for name := range fixed {
		served = append(served, `{"name":"`+name+`",`+schema+`}`)
	}
	for _, name := range named {
		served = append(served, `{"name":"`+strings.ToLower(name)+`",`+schema+`}`)
	}
	served = append(served, `{"name":"create_refund",`+schema+`}`)
	list := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(list, []byte("["+strings.Join(served, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", list)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text", noMail},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr
	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_bills", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	connect := func(name, vendor string, args, more map[string]any) {
		t.Helper()
		as := map[string]any{"name": name, "tool": name, "url": relayURL, "audience": relayURL, "credential": relayToken, "mode": "relay",
			"idempotency_argument": "planque_op", "app": "stripe", "vendor_tool": vendor}
		if args != nil {
			as["fixed_arguments"] = args
		}
		for k, v := range more {
			as[k] = v
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, as); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	connect("create_refund", "stripe_api_write", map[string]any{"stripe_api_operation_id": "PostRefunds"}, map[string]any{"amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2})
	var acts []string
	for name, op := range fixed {
		args := map[string]any{"stripe_api_operation_id": op}
		if name == "finalize_invoice" {
			args["auto_advance"] = "false" // the other one may charge the customer, so it's money
		}
		connect(name, "stripe_api_write", args, nil)
		acts = append(acts, name)
	}
	for _, name := range named {
		connect(strings.ToLower(name), name, nil, nil)
		acts = append(acts, strings.ToLower(name))
	}

	reached := func() int64 {
		t.Helper()
		resp, err := http.Get("http://" + relay + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var c struct{ Received, Calls int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received + c.Calls
	}
	try := func(when, tool, op string, goes bool) {
		t.Helper()
		before := reached()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"invoice": "in_1", "kiff_operation_id": op}}})
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		of, _ := meta["dev.kiff/call"].(map[string]any)
		more := reached() - before
		if goes && (code != http.StatusOK || more != 1 || of["state"] == "held" || of["state"] == "refused") {
			t.Errorf("%s: %s should go: %d more calls, %d %v", when, tool, more, code, out)
		}
		if !goes && (more != 0 || code == http.StatusOK && out["error"] == nil && of["state"] != "held" && of["state"] != "refused") {
			t.Errorf("%s: %s should reach nothing: %d more calls, %d %v", when, tool, more, code, out)
		}
	}

	refunds := map[string]any{"id": "card-refunds", "subject": "agt_bills", "domain": "gateway", "on_exceed": "owner",
		"grants":     []map[string]any{{"action": "create_refund", "opens": []map[string]any{{"class": "money"}}}},
		"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": 2000, "window": "calendar_day"}, {"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, refunds); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("a Card for refunds: %d %v", code, out)
	}
	for _, act := range acts {
		try("under a Card for refunds", act, "old-"+act, false)
	}

	finalises := map[string]any{"id": "card-finalises", "subject": "agt_bills", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "finalize_invoice", "opens": []map[string]any{{"class": "irreversible"}}},
			{"action": "finalize_collect", "opens": []map[string]any{{"class": "irreversible"}}}, {"action": "void_invoice"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 2, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, finalises); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("a Card that finalises: %d %v", code, out)
	}
	yes := func(op string) {
		t.Helper()
		_, out := call(t, http.MethodGet, api+"/v1/me/card-exceptions?status=held", owner, nil)
		held, _ := out["exceptions"].([]any)
		for _, h := range held {
			x, _ := h.(map[string]any)
			if x["action"] != "finalize_invoice" {
				continue
			}
			if code, got := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+fmt.Sprint(x["id"])+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
				t.Fatalf("their yes to %s: %d %v", op, code, got)
			}
			return
		}
		t.Fatalf("%s isn't among what waits for its owner: %v", op, out)
	}
	try("before their yes", "finalize_invoice", "op-first", false)
	yes("op-first")
	try("on their yes", "finalize_invoice", "op-first", true)
	for _, act := range acts {
		if act != "finalize_invoice" {
			try("under a Card that finalises", act, "new-"+act, false)
		}
	}
	try("another, with no yes of its own", "finalize_invoice", "op-second", false)
}
