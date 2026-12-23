package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Sending invoices, through the gateway, permitGate and decide. A relay's
// tools (permit mode), classed by the vendor's reviewed table: without the
// opening, a finalise and a send are closed; with it, each finalise and each
// send is held for the owner, a second send asking again, and the ask says
// what leaves (number, client, amount, recipient, subject, message) in the
// reader's language. A cancel and an unmark stay closed, by_einvoice is
// refused, and a send to any address but the client's on file, an invoice
// with no client, or a client with no email is refused and recorded. Sealed
// tools of the same names (no reviewed table: an owner's own connection) are
// never opened by the opening: closed with it and without. Nothing reaches
// the vendor's writes.
func TestSendingAnInvoiceIsHeldWithWhatLeavesAndRefusedOffFile(t *testing.T) {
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
	relay, direct := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct)
	relayURL := "http://" + relay + "/v1/relay"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_inv", "roles": []string{"gateway_agent"}})

	// The four invoice tools, as a relay's (suffix _r) and sealed (_s).
	tools := map[string]bool{"get_client_invoice": true, "get_client": true, "send_client_invoice": false, "change_client_invoice_status": false, "update_client": false}
	short := map[string]string{"get_client_invoice": "inv", "get_client": "client", "send_client_invoice": "send", "change_client_invoice_status": "fin", "update_client": "upd"}
	for vendor, read := range tools {
		r := map[string]any{"name": short[vendor] + "_r", "url": relayURL, "tool": vendor, "mode": "verify", "audience": relayURL, "app": "qonto", "read_only": read,
			"idempotency_argument": "idempotency_key"}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, r); code != http.StatusCreated {
			t.Fatalf("connect %s_r: %d %v", short[vendor], code, out)
		}
		s := map[string]any{"name": short[vendor] + "_s", "url": "http://" + direct + "/", "tool": vendor, "app": "qonto", "read_only": read}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, s); code != http.StatusCreated {
			t.Fatalf("connect %s_s: %d %v", short[vendor], code, out)
		}
	}

	grants := func(open bool) []map[string]any {
		var gs []map[string]any
		for _, sfx := range []string{"_r", "_s"} {
			gs = append(gs, map[string]any{"action": "inv" + sfx}, map[string]any{"action": "client" + sfx})
			fin, send := map[string]any{"action": "fin" + sfx}, map[string]any{"action": "send" + sfx}
			if open {
				fin["opens"] = []map[string]any{{"class": "irreversible", "argument": "operation", "value": "finalize"}}
				send["opens"] = []map[string]any{{"class": "irreversible", "argument": "channel", "value": "email"}}
			}
			gs = append(gs, fin, send)
		}
		return gs
	}
	issue := func(open bool) {
		card := map[string]any{"id": "card-inv", "subject": "agt_inv", "domain": "gateway", "grants": grants(open),
			"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
		if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card (open %v): %d %v", open, code, out)
		}
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		// Each call is a new one, never a repeat of an identical earlier
		// call, unless the test retries one by its operation id.
		args = maps.Clone(args)
		if _, retry := args["kiff_operation_id"]; !retry {
			args["kiff_operation_id"] = fmt.Sprintf("op-inv-%d", op)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if e, refused := out["error"]; code == http.StatusOK && refused {
			// Refused as the call's arguments (a fixed one set): never run.
			raw, _ := json.Marshal(e)
			return false, string(raw)
		}
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(res)
		isErr, _ := res["isError"].(bool)
		return !isErr, string(raw)
	}
	sent := func(addr string) int {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var calls struct{ Sent int }
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		return calls.Sent
	}
	held := func(lang string) string {
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Accept-Language", lang)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var page struct {
			Exceptions []map[string]any `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		raw, _ := json.Marshal(page.Exceptions)
		return string(raw)
	}
	countIn := func(s, sub string) int { return strings.Count(s, sub) }
	toClient := map[string]any{"id": "inv-1", "send_to": []any{"billing@acme.example"}, "email_title": "Invoice F-2026-001", "email_body": "Hello,\nHere is your invoice.\nThanks"}

	// Without the opening: both closed, on both paths.
	issue(false)
	for _, sfx := range []string{"_r", "_s"} {
		if ok, text := callTool("fin"+sfx, map[string]any{"id": "inv-1", "finalize": true}); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("fin%s without the opening: %v %s", sfx, ok, text)
		}
		if ok, text := callTool("send"+sfx, toClient); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("send%s without the opening: %v %s", sfx, ok, text)
		}
	}

	// With it: each finalise and send is held, asked each time, with what leaves.
	issue(true)
	if ok, text := callTool("fin_r", map[string]any{"id": "inv-1", "finalize": true}); ok || !strings.Contains(text, "mandate_owner_required") {
		t.Fatalf("fin_r with the opening: %v %s", ok, text)
	}
	for i := 0; i < 2; i++ {
		if ok, text := callTool("send_r", toClient); ok || !strings.Contains(text, "mandate_owner_required") {
			t.Fatalf("send_r #%d with the opening: %v %s", i+1, ok, text)
		}
	}
	// A sealed tool of the same name isn't the reviewed vendor tool: the opening doesn't open it.
	if ok, text := callTool("fin_s", map[string]any{"id": "inv-1", "finalize": true}); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("fin_s with the opening: %v %s", ok, text)
	}
	if ok, text := callTool("send_s", toClient); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("send_s with the opening: %v %s", ok, text)
	}
	en := held("en")
	finAsk := "Finalise invoice F-2026-001 to Acme SARL? 120.00 EUR. After this, it can't be changed or deleted."
	sendAsk := `Send invoice F-2026-001 to Acme SARL? 120.00 EUR, by email to billing@acme.example.\nSubject: Invoice F-2026-001\nMessage: Hello,\nHere is your invoice.\nThanks`
	// One finalise and one send, each its own hold: the send asked for twice
	// while it waits is one question, and says so after the ask.
	// The line the apps draw, reason_text, is the ask itself.
	if countIn(en, `"reason_text":"`+finAsk+`"`) != 1 || countIn(en, `"reason_text":"`+sendAsk) != 1 ||
		countIn(en, `"reason_text":"`+sendAsk+` · Asked for again while it waited: a yes does it once"`) != 1 {
		t.Fatalf("the asks: %d finalise, %d send, in %s", countIn(en, `"reason_text":"`+finAsk), countIn(en, `"reason_text":"`+sendAsk), en)
	}
	if fr := held("fr"); !strings.Contains(fr, "Envoyer la facture F-2026-001 à Acme SARL ? 120.00 EUR, par e-mail à billing@acme.example.") {
		t.Fatalf("the French ask: %s", fr)
	}

	// Still closed with the opening: a cancel, an unmark, and the e-invoicing network.
	for _, sfx := range []string{"_r"} {
		for _, flag := range []string{"cancel", "unmark_as_paid"} {
			if ok, text := callTool("fin"+sfx, map[string]any{"id": "inv-1", flag: true}); ok || !strings.Contains(text, "mandate_category_closed") {
				t.Fatalf("fin%s %s: %v %s", sfx, flag, ok, text)
			}
		}
		einv := map[string]any{"id": "inv-1", "send_to": []any{"billing@acme.example"}, "by_einvoice": true}
		if ok, text := callTool("send"+sfx, einv); ok || !strings.Contains(text, "by_einvoice") {
			t.Fatalf("send%s by_einvoice: %v %s", sfx, ok, text)
		}
		// Refused before KIFF decides: another address, an extra one, no client, a client with no email.
		for _, c := range []struct {
			args   map[string]any
			reason string
		}{
			{map[string]any{"id": "inv-1", "send_to": []any{"someone@else.example"}}, "invoice_recipient_not_on_file"},
			{map[string]any{"id": "inv-1", "send_to": []any{"billing@acme.example", "someone@else.example"}}, "invoice_recipient_not_on_file"},
			{map[string]any{"id": "inv-1"}, "invoice_recipient_not_on_file"},
			{map[string]any{"id": "inv-noclient", "send_to": []any{"billing@acme.example"}}, "invoice_unread"},
			{map[string]any{"id": "inv-noemail", "send_to": []any{"billing@acme.example"}}, "invoice_unread"},
			// The ask shows the whole message, so one longer than an ask shows is refused.
			{map[string]any{"id": "inv-1", "send_to": []any{"billing@acme.example"}, "email_body": "1\n2\n3\n4\n5\n6\n7\n8\n9"}, "invoice_email_too_long"},
			{map[string]any{"id": "inv-1", "send_to": []any{"billing@acme.example"}, "email_title": "Invoice\nBcc: x@y.example"}, "invoice_email_too_long"},
		} {
			if ok, text := callTool("send"+sfx, c.args); ok || !strings.Contains(text, c.reason) {
				t.Fatalf("send%s %v: want %s, got %v %s", sfx, c.args, c.reason, ok, text)
			}
		}
	}
	if sent(relay) != 0 || sent(direct) != 0 {
		t.Fatalf("an invoice write reached the vendor: relay %d, sealed %d", sent(relay), sent(direct))
	}

	// The refusals are in the Record, in KIFF's words.
	req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/activity?show=refused", nil)
	req.Header.Set("Authorization", "Bearer "+owner)
	req.Header.Set("Accept-Language", "en")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Calls []struct {
			ActionName string `json:"action_name"`
			Reason     string `json:"reason"`
		} `json:"calls"`
	}
	_ = json.NewDecoder(r.Body).Decode(&page)
	r.Body.Close()
	lines := map[string]int{}
	for _, c := range page.Calls {
		lines[c.Reason]++
	}
	for _, want := range []string{"It tried to send the invoice to an address that isn't the client's on file.", "KIFF couldn't read the invoice to show you what you'd approve."} {
		if lines[want] == 0 {
			t.Fatalf("no Record line %q in %s", want, fmt.Sprint(lines))
		}
	}

	// An approved hold is sent only for what the owner was shown. A finalise
	// approved as asked is sent; one whose draft total changed after the
	// hold (an agent's draft update) ends unsent, its answer void.
	holdOf := func(invoice string) string {
		raw := held("en")
		var es []map[string]any
		_ = json.Unmarshal([]byte(raw), &es)
		for _, e := range es {
			if a, _ := e["arguments"].(map[string]any); a["id"] == invoice && e["action"] == "fin_r" {
				return e["id"].(string)
			}
		}
		t.Fatalf("no hold for %s in %s", invoice, raw)
		return ""
	}
	approve := func(id string) {
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+id+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve %s: %d %v", id, code, out)
		}
	}
	for _, c := range []struct {
		invoice, total string
		sends          bool
	}{{"inv-noemail", "", true}, {"inv-edit", "10000.00", false}} {
		opID := "op-approved-" + c.invoice
		finalise := func() (bool, string) {
			return callTool("fin_r", map[string]any{"id": c.invoice, "finalize": true, "kiff_operation_id": opID})
		}
		if ok, text := finalise(); ok || !strings.Contains(text, "mandate_owner_required") {
			t.Fatalf("%s: the first call: %v %s", c.invoice, ok, text)
		}
		if c.total != "" {
			resp, err := http.Post("http://"+relay+"/invoices/"+c.invoice+"/total?value="+c.total, "", nil)
			if err != nil || resp.StatusCode != http.StatusNoContent {
				t.Fatalf("edit %s: %v %v", c.invoice, resp, err)
			}
			resp.Body.Close()
		}
		approve(holdOf(c.invoice))
		before := sent(relay)
		ok, text := finalise()
		switch {
		case c.sends && (!ok || sent(relay) != before+1):
			t.Fatalf("%s approved as asked wasn't sent: %v %s", c.invoice, ok, text)
		case !c.sends && (ok || !strings.Contains(text, "mandate_ask_changed") || sent(relay) != before):
			t.Fatalf("%s changed after its hold: %v %s (sent %d → %d)", c.invoice, ok, text, before, sent(relay))
		}
	}

	// A send whose client's address changed after the hold is refused on the
	// approved retry: it's read again, and the address isn't on file now.
	{
		beta := map[string]any{"id": "inv-beta", "send_to": []any{"pay@beta.example"}, "kiff_operation_id": "op-beta-moved"}
		if ok, text := callTool("send_r", beta); ok || !strings.Contains(text, "mandate_owner_required") {
			t.Fatalf("the send to Beta: %v %s", ok, text)
		}
		setEmail := func(v string) {
			resp, err := http.Post("http://"+relay+"/clients/cl-2/email?value="+v, "", nil)
			if err != nil || resp.StatusCode != http.StatusNoContent {
				t.Fatalf("set cl-2's email: %v %v", resp, err)
			}
			resp.Body.Close()
		}
		setEmail("new@beta.example")
		var id string
		var es []map[string]any
		_ = json.Unmarshal([]byte(held("en")), &es)
		for _, e := range es {
			if a, _ := e["arguments"].(map[string]any); a["id"] == "inv-beta" {
				id, _ = e["id"].(string)
			}
		}
		approve(id)
		before := sent(relay)
		if ok, text := callTool("send_r", beta); ok || !strings.Contains(text, "invoice_recipient_not_on_file") || sent(relay) != before {
			t.Fatalf("an approved send whose address moved: %v %s", ok, text)
		}
		// Its hold is closed with the refusal: nothing is left in Needs you that can lead to nothing.
		if code, e := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+id, owner, nil); code != http.StatusOK || e["status"] != "invalidated" {
			t.Fatalf("the refused send's hold: %d %v", code, e)
		}
		setEmail("pay@beta.example")
	}

	// A Card that can change clients can put an address on file itself: a
	// send by an agent whose Card covers update_client is refused, whatever
	// the address.
	gs := grants(true)
	gs = append(gs, map[string]any{"action": "upd_r"})
	card := map[string]any{"id": "card-inv", "subject": "agt_inv", "domain": "gateway", "grants": gs,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card with update_client: %d %v", code, out)
	}
	if ok, text := callTool("send_r", map[string]any{"id": "inv-beta", "send_to": []any{"pay@beta.example"}}); ok || !strings.Contains(text, "invoice_client_writable_by_agent") {
		t.Fatalf("a send by an agent whose Card can change clients: %v %s", ok, text)
	}
}
